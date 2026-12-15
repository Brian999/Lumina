package ffmpeg

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

// LocateEmbedded unpacks the gzip-compressed ffmpeg/ffprobe payloads embedded
// in Lumina.exe into dir on first use and selects them. Keeping the tools
// compressed cuts the executable by ~90 MB.
func (f *FFmpeg) LocateEmbedded(dir string, ffmpegGz, ffprobeGz []byte) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	if !extractGzTool(dir, "ffmpeg.exe", ffmpegGz) {
		return false
	}
	if !extractGzTool(dir, "ffprobe.exe", ffprobeGz) {
		return false
	}
	return f.Locate(dir, "")
}

func extractGzTool(dir, name string, gz []byte) bool {
	target := filepath.Join(dir, name)
	stamp := target + ".sha1"
	sum := sha1.Sum(gz)
	want := hex.EncodeToString(sum[:])
	if cur, err := os.ReadFile(stamp); err == nil && string(cur) == want {
		if st, err := os.Stat(target); err == nil && st.Size() > 0 {
			return true
		}
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return false
	}
	defer zr.Close()
	tmp := target + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return false
	}
	if _, err := io.Copy(out, zr); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return false
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	_ = os.WriteFile(stamp, []byte(want), 0o644)
	return true
}
