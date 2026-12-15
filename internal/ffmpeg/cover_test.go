package ffmpeg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractFolderCoverCopiesJPEG(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "cover.jpg")
	payload := []byte{0xff, 0xd8, 0xff, 0xdb, 1, 2, 3}
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "art.jpg")
	// No ffmpeg binary is needed for the JPEG fast path.
	ok := NewFFmpeg().ExtractFolderCover(dir, out)
	if !ok {
		t.Fatal("expected folder cover to be copied")
	}
	got, err := os.ReadFile(out)
	if err != nil || len(got) != len(payload) {
		t.Fatalf("output = %v, %v", len(got), err)
	}
}

func TestExtractFolderCoverMissing(t *testing.T) {
	dir := t.TempDir()
	if NewFFmpeg().ExtractFolderCover(dir, filepath.Join(dir, "art.jpg")) {
		t.Fatal("expected false without artwork")
	}
}
