package photo

import (
	"os"
	"testing"
)

func TestExtractFakeRaw(t *testing.T) {
	data, err := os.ReadFile("../../testdata/Photos/fake.cr2")
	if err != nil {
		t.Skip("sample not present")
	}
	_ = data
	jpg, err := ExtractEmbeddedJPEG("../../testdata/Photos/fake.cr2")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if len(jpg) < 1000 {
		t.Fatalf("too small: %d", len(jpg))
	}
	m := ReadMeta("../../testdata/Photos/fake.cr2")
	t.Logf("dims=%dx%d", m.Width, m.Height)
}

func TestReadMetaJpeg(t *testing.T) {
	m := ReadMeta("../../testdata/Photos/sample1.jpg")
	if m.Width != 1920 || m.Height != 1200 {
		t.Fatalf("dims = %dx%d", m.Width, m.Height)
	}
	if m.Format != "JPG" {
		t.Fatalf("format = %q", m.Format)
	}
}
