package ffmpeg

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestAutoDownloadFromLocalMirror(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows binaries")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not in PATH")
	}
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(srcFile, []byte("package main\nimport \"fmt\"\nfunc main(){fmt.Println(\"ffmpeg version test-build\")}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func(name string) string {
		out := filepath.Join(srcDir, name)
		cmd := exec.Command(goBin, "build", "-o", out, srcFile)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", name, err, b)
		}
		return out
	}
	ff := build("ffmpeg.exe")
	fp := build("ffprobe.exe")
	zipPath := filepath.Join(srcDir, "engine.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for _, pair := range [][2]string{{ff, "ffmpeg-build/bin/ffmpeg.exe"}, {fp, "ffmpeg-build/bin/ffprobe.exe"}} {
		data, err := os.ReadFile(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}
	zipData, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(zipData)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipData)
	}))
	defer ts.Close()
	t.Setenv("LUMINA_ENGINE_URL", ts.URL+"/engine.zip")

	dest := filepath.Join(t.TempDir(), "engine")
	var phases []string
	manifest, err := AutoDownload(context.Background(), dest, func(p DownloadProgress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatalf("AutoDownload: %v", err)
	}
	if !strings.Contains(manifest.Version, "test-build") {
		t.Fatalf("version = %q", manifest.Version)
	}
	if manifest.Source != ts.URL+"/engine.zip" {
		t.Fatalf("source = %q", manifest.Source)
	}
	if _, err := os.Stat(filepath.Join(dest, "ffmpeg.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "ffprobe.exe")); err != nil {
		t.Fatal(err)
	}
	if m, ok := ReadEngineManifest(dest); !ok || m.Version != manifest.Version {
		t.Fatalf("manifest roundtrip = %+v ok=%v", m, ok)
	}
	found := map[string]bool{}
	for _, p := range phases {
		found[p] = true
	}
	for _, want := range []string{"download", "extract", "verify", "done"} {
		if !found[want] {
			t.Fatalf("missing phase %q in %v", want, phases)
		}
	}
}
