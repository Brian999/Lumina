package photo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Meta holds read-only metadata extracted from an image file.
type Meta struct {
	Format      string `json:"format,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Camera      string `json:"camera,omitempty"`
	Lens        string `json:"lens,omitempty"`
	DateTaken   string `json:"dateTaken,omitempty"`
	Exposure    string `json:"exposure,omitempty"`
	Aperture    string `json:"aperture,omitempty"`
	ISO         string `json:"iso,omitempty"`
	FocalLength string `json:"focalLength,omitempty"`
	GPSLat      string `json:"gpsLat,omitempty"`
	GPSLon      string `json:"gpsLon,omitempty"`
	Orientation int    `json:"orientation,omitempty"`
	Description string `json:"description,omitempty"`
	Artist      string `json:"artist,omitempty"`
	Copyright   string `json:"copyright,omitempty"`
	Keywords    string `json:"keywords,omitempty"`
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

// Camera RAW formats that browsers/ffmpeg cannot decode directly.
var rawExts = map[string]bool{
	".dng": true, ".cr2": true, ".cr3": true, ".nef": true, ".arw": true, ".orf": true,
	".rw2": true, ".pef": true, ".raf": true, ".srw": true, ".x3f": true, ".3fr": true,
	".erf": true, ".kdc": true, ".mrw": true, ".nrw": true, ".rwl": true, ".sr2": true,
	".srf": true, ".dcr": true, ".iiq": true, ".heic": true, ".heif": true,
}

// Browser-native formats can be served as-is when server-side rendering fails.
var browserExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".jpe": true, ".jfif": true, ".png": true, ".webp": true,
	".gif": true, ".bmp": true, ".svg": true, ".avif": true, ".ico": true,
}

// IsPhoto reports whether the extension is a supported photo format.
func IsPhoto(name string) bool {
	return photoExts[strings.ToLower(filepath.Ext(name))]
}

// IsRaw reports whether the format needs RAW/embedded-preview handling.
func IsRaw(name string) bool { return rawExts[strings.ToLower(filepath.Ext(name))] }

// IsBrowserNative reports whether the browser can display the original file.
func IsBrowserNative(name string) bool { return browserExts[strings.ToLower(filepath.Ext(name))] }

// Mime returns the content type for a photo extension.
func Mime(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".svg":
		return "image/svg+xml"
	case ".avif":
		return "image/avif"
	case ".ico":
		return "image/x-icon"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".heic", ".heif":
		return "image/heic"
	default:
		return "application/octet-stream"
	}
}

var svgDims = regexp.MustCompile(`(?i)(width|height)\s*=\s*["']\s*([0-9.]+)(px)?\s*["']`)
var svgViewBox = regexp.MustCompile(`(?i)viewBox\s*=\s*["']\s*[0-9.\-]+\s+[0-9.\-]+\s+([0-9.]+)\s+([0-9.]+)`)

// ReadMeta extracts dimensions and common EXIF fields without decoding pixels.
func ReadMeta(path string) *Meta {
	meta := &Meta{Format: strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))}
	ext := strings.ToLower(filepath.Ext(path))

	if ext == ".svg" {
		if data, err := os.ReadFile(path); err == nil {
			if m := svgViewBox.FindSubmatch(data); len(m) == 3 {
				meta.Width, _ = strconv.Atoi(string(m[1]))
				meta.Height, _ = strconv.Atoi(string(m[2]))
			}
			for _, m := range svgDims.FindAllSubmatch(data, -1) {
				v, _ := strconv.ParseFloat(string(m[2]), 64)
				if strings.EqualFold(string(m[1]), "width") && meta.Width == 0 {
					meta.Width = int(math.Round(v))
				}
				if strings.EqualFold(string(m[1]), "height") && meta.Height == 0 {
					meta.Height = int(math.Round(v))
				}
			}
		}
		return meta
	}

	// Header-only dimensions for standard formats.
	if ext == ".jpg" || ext == ".jpeg" || ext == ".jpe" || ext == ".jfif" || ext == ".png" || ext == ".gif" {
		if f, err := os.Open(path); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil {
				meta.Width, meta.Height = cfg.Width, cfg.Height
			}
			_ = f.Close()
		}
	}
	if ext == ".webp" {
		if w, h := webpSize(path); w > 0 {
			meta.Width, meta.Height = w, h
		}
	}
	if ext == ".bmp" {
		if w, h := bmpSize(path); w > 0 {
			meta.Width, meta.Height = w, h
		}
	}

	// EXIF works for JPEG, TIFF and most camera RAW (TIFF-based).
	if ex, ok := readExif(path, ext); ok {
		ex.applyTo(meta)
	}
	if meta.Width == 0 || meta.Height == 0 {
		if data, err := ExtractEmbeddedJPEG(path); err == nil && len(data) > 0 {
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				meta.Width, meta.Height = cfg.Width, cfg.Height
			}
		}
	}
	return meta
}

func webpSize(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	buf := make([]byte, 30)
	n, _ := f.ReadAt(buf, 0)
	if n < 30 || string(buf[0:4]) != "RIFF" || string(buf[8:12]) != "WEBP" {
		return 0, 0
	}
	switch string(buf[12:16]) {
	case "VP8X":
		w := 1 + int(buf[24]) | int(buf[25])<<8 | int(buf[26])<<16
		h := 1 + int(buf[27]) | int(buf[28])<<8 | int(buf[29])<<16
		return w, h
	case "VP8 ":
		w := int(binary.LittleEndian.Uint16(buf[26:28])) & 0x3fff
		h := int(binary.LittleEndian.Uint16(buf[28:30])) & 0x3fff
		return w, h
	case "VP8L":
		b := buf[21:25]
		w := 1 + (int(b[0]) | int(b[1]&0x3f)<<8)
		h := 1 + (int(b[1]>>6) | int(b[2])<<2 | int(b[3]&0x0f)<<10)
		return w, h
	}
	return 0, 0
}

func bmpSize(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	buf := make([]byte, 26)
	n, _ := f.ReadAt(buf, 0)
	if n < 26 || buf[0] != 'B' || buf[1] != 'M' {
		return 0, 0
	}
	w := int(int32(binary.LittleEndian.Uint32(buf[18:22])))
	h := int(int32(binary.LittleEndian.Uint32(buf[22:26])))
	if h < 0 {
		h = -h
	}
	return w, h
}

// ExtractEmbeddedJPEG finds the largest JPEG preview embedded in a RAW/HEIC
// style container. Many cameras store a full-size JPEG next to the raw data.
func ExtractEmbeddedJPEG(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) > 160<<20 {
		data = data[:160<<20]
	}
	var best []byte
	bestW, bestH := 0, 0
	pos := 0
	for attempts := 0; attempts < 64; attempts++ {
		i := bytes.Index(data[pos:], []byte{0xFF, 0xD8, 0xFF})
		if i < 0 {
			break
		}
		start := pos + i
		pos = start + 2
		end := bytes.Index(data[start:], []byte{0xFF, 0xD9})
		if end < 0 {
			continue
		}
		cand := data[start : start+end+2]
		if len(cand) < 1024 || len(cand) > 25<<20 {
			continue
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(cand))
		if err != nil || cfg.Width < 200 || cfg.Height < 200 {
			continue
		}
		if len(cand) > len(best) {
			best = cand
			bestW, bestH = cfg.Width, cfg.Height
		}
	}
	if best == nil {
		return nil, errors.New("no embedded JPEG found")
	}
	out := make([]byte, len(best))
	copy(out, best)
	_ = bestW
	_ = bestH
	return out, nil
}
