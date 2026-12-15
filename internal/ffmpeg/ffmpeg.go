package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FFmpeg locates and drives the ffmpeg/ffprobe binaries.
type FFmpeg struct {
	mu      sync.RWMutex
	binDir  string
	ffmpeg  string
	ffprobe string
	version string
	lastErr string
}

// NewFFmpeg returns an empty locator.
func NewFFmpeg() *FFmpeg { return &FFmpeg{} }

// Locate searches for ffmpeg/ffprobe. extra may be a directory or an exe path.
func (f *FFmpeg) Locate(extra string, exeDir string) bool {
	candidates := []string{}
	if extra != "" {
		if st, err := os.Stat(extra); err == nil && st.IsDir() {
			candidates = append(candidates, extra)
		} else if st, err := os.Stat(extra); err == nil && !st.IsDir() {
			candidates = append(candidates, filepath.Dir(extra))
		}
	}
	if exeDir != "" {
		candidates = append(candidates, exeDir, filepath.Join(exeDir, "bin"))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, wd, filepath.Join(wd, "bin"))
	}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		candidates = append(candidates,
			filepath.Join(la, "Lumina", "bin"),
			filepath.Join(la, "PrismPlayer", "bin"),
			filepath.Join(la, "Microsoft", "WinGet", "Links"),
		)
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "ffmpeg", "bin"))
	}
	candidates = append(candidates,
		`C:\ffmpeg\bin`, `D:\ffmpeg\bin`, `D:\tool\ffmpeg\bin`, `C:\tools\ffmpeg\bin`,
	)
	// PATH lookup.
	if p, err := exec.LookPath("ffmpeg.exe"); err == nil {
		candidates = append(candidates, filepath.Dir(p))
	}

	seen := map[string]bool{}
	for _, dir := range candidates {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		ff := filepath.Join(dir, "ffmpeg.exe")
		fp := filepath.Join(dir, "ffprobe.exe")
		if !fileExists(ff) || !fileExists(fp) {
			continue
		}
		f.mu.Lock()
		f.binDir, f.ffmpeg, f.ffprobe = dir, ff, fp
		f.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if line, err := f.ffmpegVersion(ctx); err == nil {
			f.mu.Lock()
			f.version = line
			f.lastErr = ""
			f.mu.Unlock()
			return true
		} else {
			f.mu.Lock()
			f.lastErr = err.Error()
			f.mu.Unlock()
		}
	}
	return false
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// Available reports whether ffmpeg has been located.
func (f *FFmpeg) Available() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ffmpeg != "" && f.ffprobe != ""
}

// Info describes the located toolchain for the UI.
func (f *FFmpeg) Info() (ok bool, dir, version, lastErr string) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ffmpeg != "" && f.ffprobe != "", f.binDir, f.version, f.lastErr
}

// Binaries returns the resolved ffmpeg and ffprobe paths.
func (f *FFmpeg) Binaries() (ffmpeg string, ffprobe string, ok bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ffmpeg, f.ffprobe, f.ffmpeg != "" && f.ffprobe != ""
}

func (f *FFmpeg) paths() (string, string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.ffmpeg == "" || f.ffprobe == "" {
		return "", "", errors.New("ffmpeg not found")
	}
	return f.ffmpeg, f.ffprobe, nil
}

func (f *FFmpeg) ffmpegVersion(ctx context.Context) (string, error) {
	ff, _, err := f.paths()
	if err != nil {
		return "", err
	}
	out, err := Command(ctx, ff, "-version").Output()
	if err != nil {
		return "", err
	}
	line := strings.SplitN(string(out), "\n", 2)[0]
	line = strings.TrimSpace(line)
	return line, nil
}

// Stream describes one elementary stream reported by ffprobe.
type Stream struct {
	Index         int               `json:"index"`
	CodecName     string            `json:"codec_name"`
	CodecLongName string            `json:"codec_long_name"`
	CodecType     string            `json:"codec_type"`
	Profile       string            `json:"profile"`
	Width         int               `json:"width"`
	Height        int               `json:"height"`
	PixFmt        string            `json:"pix_fmt"`
	SampleRate    string            `json:"sample_rate"`
	Channels      int               `json:"channels"`
	ChannelLayout string            `json:"channel_layout"`
	BitRate       string            `json:"bit_rate"`
	Duration      string            `json:"duration"`
	AvgFrameRate  string            `json:"avg_frame_rate"`
	Disposition   map[string]int    `json:"disposition"`
	Tags          map[string]string `json:"tags"`
}

// ProbeResult is the subset of ffprobe JSON that the player uses.
type ProbeResult struct {
	Streams []Stream `json:"streams"`
	Format  struct {
		Filename   string            `json:"filename"`
		FormatName string            `json:"format_name"`
		FormatLong string            `json:"format_long_name"`
		Duration   string            `json:"duration"`
		Size       string            `json:"size"`
		BitRate    string            `json:"bit_rate"`
		ProbeScore int               `json:"probe_score"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

// Duration returns the container duration in seconds.
func (p *ProbeResult) Duration() float64 {
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		return d
	}
	// Fall back to the longest stream duration.
	best := 0.0
	for _, s := range p.Streams {
		if d, err := strconv.ParseFloat(s.Duration, 64); err == nil && d > best {
			best = d
		}
	}
	return best
}

// FirstOfType returns the first stream with the given codec type.
func (p *ProbeResult) FirstOfType(t string) *Stream {
	for i := range p.Streams {
		if p.Streams[i].CodecType == t {
			return &p.Streams[i]
		}
	}
	return nil
}

// SubtitleStreams returns subtitle streams that ffmpeg can convert to text.
func (p *ProbeResult) SubtitleStreams() []Stream {
	var out []Stream
	for _, s := range p.Streams {
		if s.CodecType != "subtitle" {
			continue
		}
		switch s.CodecName {
		case "subrip", "srt", "ass", "ssa", "webvtt", "mov_text", "text", "microdvd", "subviewer", "subviewer1", "sami", "realtext", "stl", "vplayer":
			out = append(out, s)
		}
	}
	return out
}

// Probe runs ffprobe on a local file or URL.
func (f *FFmpeg) Probe(ctx context.Context, target string, timeout time.Duration) (*ProbeResult, error) {
	_, fp, err := f.paths()
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-analyzeduration", "8M",
		"-probesize", "8M",
	}
	if isRemote(target) {
		args = append(args, "-rw_timeout", "15000000")
	}
	args = append(args, target)
	cmd := Command(ctx, fp, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("ffprobe timed out")
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("ffprobe: %s", firstLines(msg, 3))
	}
	var res ProbeResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return nil, fmt.Errorf("ffprobe json: %w", err)
	}
	return &res, nil
}

func isRemote(target string) bool {
	t := strings.ToLower(target)
	for _, p := range []string{"http://", "https://", "rtsp://", "rtmp://", "mms://", "udp://", "tcp://", "ftp://", "srt://"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " | ")
}

// RunProgress is emitted by Run.
type RunProgress struct {
	Percent float64
	Seconds float64
	Speed   string
}

// Run executes ffmpeg with progress reporting on stdout.
// total is the expected duration in seconds; when <= 0 progress is reported
// without a percentage.
func (f *FFmpeg) Run(ctx context.Context, args []string, total float64, onProgress func(RunProgress)) error {
	ff, _, err := f.paths()
	if err != nil {
		return err
	}
	full := []string{"-hide_banner", "-nostdin", "-v", "error", "-progress", "pipe:1", "-nostats"}
	full = append(full, args...)
	cmd := Command(ctx, ff, full...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr limitedBuffer
	stderr.max = 16 * 1024
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "out_time_us", "out_time_ms":
			us, _ := strconv.ParseFloat(val, 64)
			sec := us / 1_000_000
			p := RunProgress{Seconds: sec}
			if total > 0 {
				p.Percent = clamp(sec/total*100, 0, 100)
			}
			if onProgress != nil {
				onProgress(p)
			}
		case "speed":
			if onProgress != nil {
				onProgress(RunProgress{Speed: val})
			}
		}
	}
	err = cmd.Wait()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg: %s", firstLines(msg, 4))
	}
	return nil
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.buf.Write(p)
	if b.buf.Len() > b.max {
		data := b.buf.Bytes()
		trimmed := append([]byte(nil), data[len(data)-b.max:]...)
		b.buf.Reset()
		b.buf.Write(trimmed)
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ExtractEmbeddedCover writes the first attached picture to out (JPEG).
func (f *FFmpeg) ExtractEmbeddedCover(ctx context.Context, input, out string) bool {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := f.Run(ctx, []string{
		"-y", "-i", input,
		"-map", "0:v:0", "-frames:v", "1",
		"-vf", "scale='min(900,iw)':-2",
		"-q:v", "3", "-f", "image2", out,
	}, 0, nil)
	if err != nil {
		return false
	}
	return fileExists(out)
}

// ExtractFolderCover picks cover.jpg/folder.jpg/front.png and writes a JPEG
// suitable for the artwork cache. This mirrors classic players that fall back
// to artwork stored next to the media file.
func (f *FFmpeg) ExtractFolderCover(dir, out string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	names := map[string]bool{"cover": true, "folder": true, "front": true, "album": true, "artwork": true}
	exts := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".bmp": true}
	var picked string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		base := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if names[base] && exts[ext] {
			picked = filepath.Join(dir, e.Name())
			if ext == ".jpg" || ext == ".jpeg" {
				break
			}
		}
	}
	if picked == "" {
		return false
	}
	if ext := strings.ToLower(filepath.Ext(picked)); ext == ".jpg" || ext == ".jpeg" {
		data, err := os.ReadFile(picked)
		if err != nil {
			return false
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return false
		}
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err = f.Run(ctx, []string{
		"-y", "-i", picked,
		"-frames:v", "1", "-vf", "scale='min(900,iw)':-2",
		"-q:v", "3", "-f", "image2", out,
	}, 0, nil)
	return err == nil && fileExists(out)
}

// ExtractVideoThumb writes a frame grab to out (JPEG).
func (f *FFmpeg) ExtractVideoThumb(ctx context.Context, input string, duration float64, out string) bool {
	ss := duration * 0.12
	if ss < 1 {
		ss = 1
	}
	if duration > 0 && ss > duration-1 {
		ss = duration / 2
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	err := f.Run(ctx, []string{
		"-y", "-ss", strconv.FormatFloat(ss, 'f', 3, 64), "-i", input,
		"-frames:v", "1",
		"-vf", "scale='min(640,iw)':-2",
		"-q:v", "4", "-f", "image2", out,
	}, 0, nil)
	if err != nil || !fileExists(out) {
		// Retry at the very beginning for streams where seeking fails.
		err = f.Run(ctx, []string{
			"-y", "-i", input, "-frames:v", "1",
			"-vf", "scale='min(640,iw)':-2", "-q:v", "4", "-f", "image2", out,
		}, 0, nil)
		return err == nil && fileExists(out)
	}
	return true
}

// Media extensions understood by the player. ffmpeg decodes far more than this,
// but the library only indexes well-known audio/video containers.
var audioExts = map[string]bool{
	".mp3": true, ".flac": true, ".wav": true, ".m4a": true, ".aac": true, ".ogg": true,
	".oga": true, ".opus": true, ".wma": true, ".ape": true, ".aiff": true, ".aif": true,
	".dsf": true, ".dff": true, ".mka": true, ".mpc": true, ".wv": true, ".tta": true,
	".ac3": true, ".dts": true, ".amr": true, ".au": true, ".m4b": true, ".caf": true,
	".alac": true, ".ra": true, ".spx": true,
}

var videoExts = map[string]bool{
	".mp4": true, ".m4v": true, ".mkv": true, ".avi": true, ".mov": true, ".wmv": true,
	".flv": true, ".webm": true, ".ts": true, ".m2ts": true, ".mts": true, ".mpg": true,
	".mpeg": true, ".vob": true, ".rmvb": true, ".rm": true, ".3gp": true, ".3g2": true,
	".ogv": true, ".asf": true, ".divx": true, ".f4v": true, ".mxf": true,
}

// KindOf classifies a filename as "audio", "video" or "" when unsupported.
func KindOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if videoExts[ext] {
		return "video"
	}
	if audioExts[ext] {
		return "audio"
	}
	if photoExts[ext] {
		return "photo"
	}
	return ""
}

var photoExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".jpe": true, ".jfif": true, ".png": true, ".webp": true,
	".gif": true, ".bmp": true, ".tif": true, ".tiff": true, ".svg": true, ".avif": true,
	".heic": true, ".heif": true, ".ico": true, ".psd": true, ".psb": true,
	".dng": true, ".cr2": true, ".cr3": true, ".nef": true, ".arw": true, ".orf": true,
	".rw2": true, ".pef": true, ".raf": true, ".srw": true, ".x3f": true, ".3fr": true,
	".erf": true, ".kdc": true, ".mrw": true, ".nrw": true, ".rwl": true, ".sr2": true,
	".srf": true, ".dcr": true, ".iiq": true,
}

// GuessMime returns a MIME type for a media file based on its extension.
func GuessMime(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v", ".m4b":
		return "video/mp4"
	case ".m4a":
		return "audio/mp4"
	case ".mov":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv", ".mka":
		return "video/x-matroska"
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".oga", ".opus", ".spx":
		return "audio/ogg"
	case ".aac":
		return "audio/aac"
	case ".wma", ".asf":
		return "audio/x-ms-wma"
	case ".avi":
		return "video/x-msvideo"
	case ".wmv":
		return "video/x-ms-wmv"
	case ".flv":
		return "video/x-flv"
	case ".ts", ".m2ts", ".mts":
		return "video/mp2t"
	case ".mpg", ".mpeg", ".vob":
		return "video/mpeg"
	case ".3gp":
		return "video/3gpp"
	case ".ogv":
		return "video/ogg"
	}
	return "application/octet-stream"
}

// WriteFileAtomic writes data to a temporary file and renames it into place.
func WriteFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// CopyTo writes everything from r to w.
func CopyTo(w io.Writer, r io.Reader) error {
	_, err := io.Copy(w, r)
	return err
}
