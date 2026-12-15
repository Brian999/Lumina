package ffmpeg

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const maxEngineArchiveBytes = 420 << 20

// DownloadProgress reports the progress of an engine download/extraction.
type DownloadProgress struct {
	Phase      string // download | extract | verify
	Downloaded int64
	Total      int64
	Percent    int
}

// EngineManifest records the installed automatic media engine.
type EngineManifest struct {
	InstalledAt time.Time `json:"installedAt"`
	AttemptedAt time.Time `json:"attemptedAt"`
	Source      string    `json:"source"`
	Version     string    `json:"version"`
	Platform    string    `json:"platform"`
}

// EngineManifestPath is the manifest stored alongside the downloaded binaries.
func EngineManifestPath(dir string) string { return filepath.Join(dir, "engine.json") }

// EngineSources lists platform-appropriate download URLs in preference order.
// LUMINA_ENGINE_URL can override the built-in mirrors for private mirrors or
// offline testing.
func EngineSources() []string {
	var srcs []string
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "arm64" {
			srcs = []string{
				"https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-winarm64-gpl.zip",
				"https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip",
				"https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip",
			}
		} else {
			srcs = []string{
				"https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip",
				"https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip",
			}
		}
	}
	if extra := strings.TrimSpace(os.Getenv("LUMINA_ENGINE_URL")); extra != "" {
		srcs = append([]string{extra}, srcs...)
	}
	return srcs
}

// ReadEngineManifest loads the manifest if present.
func ReadEngineManifest(dir string) (EngineManifest, bool) {
	var m EngineManifest
	data, err := os.ReadFile(EngineManifestPath(dir))
	if err != nil {
		return m, false
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, false
	}
	return m, true
}

func writeEngineManifest(dir string, m EngineManifest) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(EngineManifestPath(dir), data)
}

// AutoDownload fetches a media engine archive appropriate for the current
// platform, extracts ffmpeg/ffprobe into destDir and verifies it runs.
func AutoDownload(ctx context.Context, destDir string, onProgress func(DownloadProgress)) (EngineManifest, error) {
	sources := EngineSources()
	if len(sources) == 0 {
		return EngineManifest{}, fmt.Errorf("no media engine build for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return EngineManifest{}, err
	}
	// Record the attempt early so automatic retries back off even on failure.
	_ = writeEngineManifest(destDir, EngineManifest{AttemptedAt: time.Now().UTC()})

	var errs []string
	for _, src := range sources {
		if ctx.Err() != nil {
			return EngineManifest{}, ctx.Err()
		}
		manifest, err := downloadFromSource(ctx, src, destDir, onProgress)
		if err == nil {
			return manifest, nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", hostOf(src), err))
	}
	return EngineManifest{}, errors.New(strings.Join(errs, "; "))
}

func hostOf(raw string) string {
	if i := strings.Index(raw, "://"); i >= 0 {
		rest := raw[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[:j]
		}
		return rest
	}
	return raw
}

func downloadFromSource(ctx context.Context, src, destDir string, onProgress func(DownloadProgress)) (EngineManifest, error) {
	report := func(p DownloadProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}
	tmpZip := filepath.Join(destDir, fmt.Sprintf(".engine-%d.zip.part", time.Now().UnixNano()))
	defer os.Remove(tmpZip)

	client := &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   20 * time.Second,
			ResponseHeaderTimeout: 45 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return EngineManifest{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Lumina/1.2")
	req.Header.Set("Accept", "application/zip,application/octet-stream,*/*")
	resp, err := client.Do(req)
	if err != nil {
		return EngineManifest{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return EngineManifest{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength
	if total > maxEngineArchiveBytes {
		return EngineManifest{}, fmt.Errorf("archive too large (%d bytes)", total)
	}
	f, err := os.OpenFile(tmpZip, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return EngineManifest{}, err
	}
	buf := make([]byte, 256*1024)
	var got int64
	lastPct := -1
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			got += int64(n)
			if got > maxEngineArchiveBytes {
				f.Close()
				return EngineManifest{}, errors.New("download exceeded size limit")
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return EngineManifest{}, werr
			}
			pct := 0
			if total > 0 {
				pct = int(got * 100 / total)
				if pct > 99 {
					pct = 99
				}
			}
			if pct != lastPct {
				lastPct = pct
				report(DownloadProgress{Phase: "download", Downloaded: got, Total: total, Percent: pct})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return EngineManifest{}, rerr
		}
	}
	if err := f.Close(); err != nil {
		return EngineManifest{}, err
	}
	report(DownloadProgress{Phase: "extract", Downloaded: got, Total: got, Percent: 99})
	staging := filepath.Join(destDir, fmt.Sprintf(".staging-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return EngineManifest{}, err
	}
	defer os.RemoveAll(staging)
	if err := ExtractEngineArchive(tmpZip, staging); err != nil {
		return EngineManifest{}, err
	}
	report(DownloadProgress{Phase: "verify", Downloaded: got, Total: got, Percent: 99})
	version, err := verifyEngineDir(ctx, staging)
	if err != nil {
		return EngineManifest{}, err
	}
	// Move validated binaries into place.
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		from := filepath.Join(staging, name)
		to := filepath.Join(destDir, name)
		_ = os.Remove(to)
		if err := os.Rename(from, to); err != nil {
			return EngineManifest{}, fmt.Errorf("install %s: %w", name, err)
		}
	}
	now := time.Now().UTC()
	manifest := EngineManifest{
		InstalledAt: now,
		AttemptedAt: now,
		Source:      src,
		Version:     version,
		Platform:    runtime.GOOS + "/" + runtime.GOARCH,
	}
	if err := writeEngineManifest(destDir, manifest); err != nil {
		return EngineManifest{}, err
	}
	report(DownloadProgress{Phase: "done", Downloaded: got, Total: got, Percent: 100})
	return manifest, nil
}

// ExtractEngineArchive extracts only ffmpeg/ffprobe from a zip archive.
func ExtractEngineArchive(zipPath, outDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer zr.Close()
	want := map[string]string{
		"ffmpeg.exe":  "ffmpeg.exe",
		"ffprobe.exe": "ffprobe.exe",
	}
	if runtime.GOOS != "windows" {
		want = map[string]string{
			"ffmpeg":  "ffmpeg",
			"ffprobe": "ffprobe",
		}
	}
	found := map[string]bool{}
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(zf.Name))
		target, ok := want[base]
		if !ok || found[target] {
			continue
		}
		if zf.UncompressedSize64 > 280<<20 {
			return fmt.Errorf("%s is too large", base)
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		outPath := filepath.Join(outDir, target)
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, cpErr := io.Copy(out, io.LimitReader(rc, 280<<20+1))
		closeErr := out.Close()
		rc.Close()
		if cpErr != nil {
			return cpErr
		}
		if closeErr != nil {
			return closeErr
		}
		found[target] = true
		if len(found) == len(want) {
			break
		}
	}
	if len(found) != len(want) {
		return errors.New("archive does not contain ffmpeg and ffprobe")
	}
	return nil
}

func verifyEngineDir(ctx context.Context, dir string) (string, error) {
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil || st.IsDir() || st.Size() == 0 {
			return "", fmt.Errorf("%s missing after extraction", name)
		}
	}
	vctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := Command(vctx, filepath.Join(dir, "ffmpeg.exe"), "-hide_banner", "-version").Output()
	if err != nil {
		return "", fmt.Errorf("downloaded ffmpeg failed to start: %w", err)
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if line == "" {
		return "", errors.New("downloaded ffmpeg reported no version")
	}
	return line, nil
}
