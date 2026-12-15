package ffmpeg

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestExtractEngineArchiveSelectsBinaries(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "engine.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	ffName, fpName := "ffmpeg.exe", "ffprobe.exe"
	if runtime.GOOS != "windows" {
		ffName, fpName = "ffmpeg", "ffprobe"
	}
	add("ffmpeg-build/bin/"+ffName, "ffmpeg-binary")
	add("ffmpeg-build/bin/"+fpName, "ffprobe-binary")
	add("ffmpeg-build/readme.txt", "ignore me")
	add("ffmpeg-build/../evil.exe", "traversal ignored")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ExtractEngineArchive(zipPath, out); err != nil {
		t.Fatalf("ExtractEngineArchive: %v", err)
	}
	for _, name := range []string{ffName, fpName} {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(data) == 0 {
			t.Fatalf("%s empty", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.exe")); err == nil {
		t.Fatal("path traversal entry should not be extracted outside outDir")
	}
}

func TestExtractEngineArchiveRejectsMissingTools(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "engine.zip")
	f, _ := os.Create(zipPath)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("readme.txt")
	_, _ = w.Write([]byte("no binaries"))
	_ = zw.Close()
	_ = f.Close()
	out := filepath.Join(dir, "out")
	_ = os.MkdirAll(out, 0o755)
	if err := ExtractEngineArchive(zipPath, out); err == nil {
		t.Fatal("expected error for archive without ffmpeg/ffprobe")
	}
}

func TestEngineSourcesForCurrentPlatform(t *testing.T) {
	if runtime.GOOS == "windows" {
		srcs := EngineSources()
		if len(srcs) == 0 {
			t.Fatal("expected Windows engine sources")
		}
		for _, s := range srcs {
			if s == "" {
				t.Fatal("empty source")
			}
		}
	}
}
