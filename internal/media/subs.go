package media

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"

	"prismplayer/internal/ffmpeg"
)

var (
	subCacheMu sync.Mutex
	subCache   = map[string]subCacheEntry{}
)

type subCacheEntry struct {
	data []byte
	at   time.Time
}

// SubtitleVTT returns WebVTT for the given track of a media source.
// trackID is "e:<streamIndex>" for embedded tracks or "x:<absolutePath>" for external files.
func (m *Manager) SubtitleVTT(ctx context.Context, source string, trackID string) ([]byte, error) {
	local := !IsRemoteSource(source)
	cacheKey := ""
	if local {
		if st, err := os.Stat(source); err == nil {
			cacheKey = fmt.Sprintf("%s|%d|%d|%s", source, st.Size(), st.ModTime().UnixMilli(), trackID)
		}
	} else {
		cacheKey = fmt.Sprintf("%s|%s|%s", source, trackID, time.Now().Format("20060102"))
	}
	key := hashKey(cacheKey)
	subCacheMu.Lock()
	if e, ok := subCache[key]; ok && time.Since(e.at) < 30*time.Minute {
		subCacheMu.Unlock()
		return e.data, nil
	}
	subCacheMu.Unlock()

	var data []byte
	var err error
	switch {
	case strings.HasPrefix(trackID, "e:"):
		idx := strings.TrimPrefix(trackID, "e:")
		data, err = m.extractEmbeddedSub(ctx, source, idx)
	case strings.HasPrefix(trackID, "x:"):
		p := strings.TrimPrefix(trackID, "x:")
		data, err = m.convertSubtitleFile(ctx, p)
	default:
		err = errors.New("unknown subtitle track")
	}
	if err != nil {
		return nil, err
	}
	data = ensureVTT(data)
	subCacheMu.Lock()
	if len(subCache) > 64 {
		subCache = map[string]subCacheEntry{}
	}
	subCache[key] = subCacheEntry{data: data, at: time.Now()}
	subCacheMu.Unlock()
	return data, nil
}

func hashKey(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])[:20]
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " | ")
}

func (m *Manager) ffmpegCapture(ctx context.Context, args []string, timeout time.Duration) ([]byte, error) {
	ff, _, ok := m.ff.Binaries()
	if !ok {
		return nil, errors.New("ffmpeg not available")
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"-hide_banner", "-nostdin", "-v", "error"}, args...)
	cmd := ffmpeg.Command(ctx, ff, full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("ffmpeg: %s", firstLines(msg, 3))
	}
	return stdout.Bytes(), nil
}

func (m *Manager) extractEmbeddedSub(ctx context.Context, source, idx string) ([]byte, error) {
	return m.ffmpegCapture(ctx, []string{"-i", source, "-map", "0:" + idx, "-f", "webvtt", "pipe:1"}, 60*time.Second)
}

func (m *Manager) convertSubtitleFile(ctx context.Context, path string) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	switch ext {
	case ".vtt":
		return ensureVTT(raw), nil
	case ".srt":
		return srtToVTT(decodeText(raw)), nil
	default:
		_ = ctx
		// ASS/SSA/SUB/SBV: let ffmpeg convert, with the file's own charset first.
		ffInput := path
		if !utf8.Valid(raw) && (ext == ".ssa" || ext == ".ass" || ext == ".srt" || ext == ".sub") {
			// ffmpeg expects UTF-8; rewrite a UTF-8 copy when the file is legacy-encoded.
			converted := decodeText(raw)
			f, err := os.CreateTemp("", "prism-sub-*"+ext)
			if err == nil {
				_, _ = f.Write(converted)
				_ = f.Close()
				ffInput = f.Name()
				defer os.Remove(f.Name())
			}
		}
		return m.ffmpegCapture(ctx, []string{"-i", ffInput, "-map", "0:s:0", "-f", "webvtt", "pipe:1"}, 60*time.Second)
	}
}

func decodeText(raw []byte) []byte {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(raw) {
		return raw
	}
	// Try GB18030 (superset of GBK) then Big5.
	if out, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), raw); err == nil && utf8.Valid(out) {
		return out
	}
	if out, _, err := transform.Bytes(traditionalchinese.Big5.NewDecoder(), raw); err == nil && utf8.Valid(out) {
		return out
	}
	return raw
}

var timestampLine = regexp.MustCompile(`^(\s*)(\d{1,2}:\d{2}:\d{2}),(\d{3})(\s*-->\s*)(\d{1,2}:\d{2}:\d{2}),(\d{3})(.*)$`)

func srtToVTT(raw []byte) []byte {
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines)+4)
	out = append(out, "WEBVTT", "")
	for _, line := range lines {
		line = strings.ReplaceAll(line, "</font>", "")
		line = stripSRTFontTags(line)
		if mm := timestampLine.FindStringSubmatch(line); mm != nil {
			line = mm[1] + mm[2] + "." + mm[3] + mm[4] + mm[5] + "." + mm[6] + mm[7]
			// WebVTT needs hours in two digits and milliseconds in three.
			line = strings.ReplaceAll(line, "-->", "--> ")
			line = strings.Join(strings.Fields(line), " ")
		}
		out = append(out, line)
	}
	res := strings.Join(out, "\n")
	res = strings.ReplaceAll(res, "\n\n\n", "\n\n")
	return []byte(res)
}

func stripSRTFontTags(s string) string {
	for {
		i := strings.Index(strings.ToLower(s), "<font")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i:], ">")
		if j < 0 {
			return s
		}
		s = s[:i] + s[i+j+1:]
	}
}

func ensureVTT(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(strings.ToUpper(trimmed), "WEBVTT") {
		text = "WEBVTT\n\n" + text
	}
	return []byte(text)
}

// ReadAllLimited reads from r with a sane upper bound to protect the server.
func ReadAllLimited(r io.Reader, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, limit))
}
