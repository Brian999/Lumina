package server

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"prismplayer/internal/library"
	"prismplayer/internal/photo"
)

// photoSem caps concurrent ffmpeg renders: 2 on low-end machines, up to 4 on
// faster CPUs, so thumbnail bursts neither starve the UI nor overload the box.
var photoSem = make(chan struct{}, photoWorkers())

func photoWorkers() int {
	n := runtime.NumCPU()
	if n < 2 {
		return 2
	}
	if n > 4 {
		return 4
	}
	return n
}

func (s *Server) photoPath(parts ...string) string {
	p := filepath.Join(append([]string{s.Paths.PhotoDir}, parts...)...)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	return p
}

func (s *Server) photoItem(r *http.Request) *library.Item {
	it := s.lookupItem(r.PathValue("id"))
	if it == nil || it.Kind != "photo" {
		return nil
	}
	return it
}

func (s *Server) photoMeta(it *library.Item) *library.PhotoMeta {
	if it.Photo != nil {
		return it.Photo
	}
	m := photo.ReadMeta(it.Path)
	return &library.PhotoMeta{
		Format: m.Format, Width: m.Width, Height: m.Height, Camera: m.Camera, Lens: m.Lens,
		DateTaken: m.DateTaken, Exposure: m.Exposure, Aperture: m.Aperture, ISO: m.ISO,
		FocalLength: m.FocalLength, GPSLat: m.GPSLat, GPSLon: m.GPSLon, Orientation: m.Orientation,
		Description: m.Description, Artist: m.Artist, Copyright: m.Copyright, Keywords: m.Keywords,
	}
}

// photoSource returns a decodable source file. RAW/HEIC containers usually
// embed a full-size JPEG preview that we extract and cache.
func (s *Server) photoSource(ctx context.Context, it *library.Item) (string, bool) {
	ext := strings.ToLower(filepath.Ext(it.Path))
	if !photo.IsRaw(it.Path) && ext != ".psd" && ext != ".psb" {
		return it.Path, true
	}
	out := s.photoPath("src", it.ID+"_"+strconv.FormatInt(it.ModTime, 10)+".jpg")
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, true
	}
	data, err := photo.ExtractEmbeddedJPEG(it.Path)
	if err != nil || len(data) == 0 {
		return it.Path, true // let ffmpeg try the original (e.g. PSD composite)
	}
	tmp := out + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil && os.Rename(tmp, out) == nil {
		return out, true
	}
	return it.Path, true
}

func (s *Server) renderPhoto(ctx context.Context, src, out, vf string) error {
	if !s.FF.Available() {
		return errors.New("ffmpeg unavailable")
	}
	select {
	case photoSem <- struct{}{}:
		defer func() { <-photoSem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	f, err := os.CreateTemp(filepath.Dir(out), "render-*.jpg")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = f.Close()
	defer os.Remove(tmp)
	args := []string{"-y", "-i", src, "-frames:v", "1", "-vf", vf, "-q:v", "3", "-f", "image2", tmp}
	if err := s.FF.Run(ctx, args, 0, nil); err != nil {
		return err
	}
	if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
		return errors.New("empty render")
	}
	return os.Rename(tmp, out)
}

func atoiClamp(s string, lo, hi int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	if n < lo {
		n = lo
	}
	if n > hi {
		n = hi
	}
	return n
}

func serveImage(w http.ResponseWriter, r *http.Request, p, mime string) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, p)
}

// photoImage renders or serves a cached derived image (thumb / preview).
func (s *Server) photoImage(w http.ResponseWriter, r *http.Request, kind string, maxPx int) {
	it := s.photoItem(r)
	if it == nil {
		http.NotFound(w, r)
		return
	}
	if kind == "preview" {
		if q := r.URL.Query().Get("w"); q != "" {
			if n := atoiClamp(q, 1024, 4096); n > 0 {
				maxPx = n
			}
		}
	}
	name := it.ID + "_" + strconv.FormatInt(it.ModTime, 10) + "_" + strconv.Itoa(maxPx) + ".jpg"
	out := s.photoPath(kind, name)
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		serveImage(w, r, out, "image/jpeg")
		return
	}
	vf := "scale='min(" + strconv.Itoa(maxPx) + ",iw)':'min(" + strconv.Itoa(maxPx) + ",ih)':force_original_aspect_ratio=decrease"
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	src, _ := s.photoSource(ctx, it)
	if err := s.renderPhoto(ctx, src, out, vf); err != nil && src != it.Path {
		_ = s.renderPhoto(ctx, it.Path, out, vf)
	}
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		serveImage(w, r, out, "image/jpeg")
		return
	}
	// Fallback 1: embedded JPEG extracted from RAW/HEIC.
	if data, err := photo.ExtractEmbeddedJPEG(it.Path); err == nil && len(data) > 0 {
		out2 := s.photoPath("embedded", name)
		if os.WriteFile(out2, data, 0o644) == nil {
			serveImage(w, r, out2, "image/jpeg")
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(data)
		return
	}
	// Fallback 2: let the WebView decode browser-native formats directly.
	if photo.IsBrowserNative(it.Path) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("Content-Type", photo.Mime(it.Path))
		http.ServeFile(w, r, it.Path)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) apiPhotoThumb(w http.ResponseWriter, r *http.Request) {
	s.photoImage(w, r, "thumb", 480)
}

func (s *Server) apiPhotoPreview(w http.ResponseWriter, r *http.Request) {
	s.photoImage(w, r, "preview", 2560)
}

func (s *Server) apiPhotoTile(w http.ResponseWriter, r *http.Request) {
	it := s.photoItem(r)
	if it == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	x, _ := strconv.Atoi(q.Get("x"))
	y, _ := strconv.Atoi(q.Get("y"))
	w0, _ := strconv.Atoi(q.Get("w"))
	h0, _ := strconv.Atoi(q.Get("h"))
	tw, _ := strconv.Atoi(q.Get("tw"))
	th, _ := strconv.Atoi(q.Get("th"))
	if x < 0 || y < 0 || w0 <= 0 || h0 <= 0 || w0 > 8192 || h0 > 8192 || tw <= 0 || th <= 0 || tw > 2048 || th > 2048 {
		http.Error(w, "invalid tile", 400)
		return
	}
	pm := s.photoMeta(it)
	if pm.Width > 0 && x+w0 > pm.Width {
		w0 = pm.Width - x
	}
	if pm.Height > 0 && y+h0 > pm.Height {
		h0 = pm.Height - y
	}
	if w0 <= 0 || h0 <= 0 {
		http.NotFound(w, r)
		return
	}
	sum := sha1.Sum([]byte(strconv.Itoa(x) + "," + strconv.Itoa(y) + "," + strconv.Itoa(w0) + "," + strconv.Itoa(h0) + "," + strconv.Itoa(tw) + "," + strconv.Itoa(th)))
	key := it.ID + "_" + strconv.FormatInt(it.ModTime, 10) + "_" + hex.EncodeToString(sum[:8]) + ".jpg"
	out := s.photoPath("tiles", key)
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		serveImage(w, r, out, "image/jpeg")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	src, _ := s.photoSource(ctx, it)
	vf := "crop=" + strconv.Itoa(w0) + ":" + strconv.Itoa(h0) + ":" + strconv.Itoa(x) + ":" + strconv.Itoa(y) +
		",scale=" + strconv.Itoa(tw) + ":" + strconv.Itoa(th) + ":flags=lanczos"
	if err := s.renderPhoto(ctx, src, out, vf); err != nil && src != it.Path {
		_ = s.renderPhoto(ctx, it.Path, out, vf)
	}
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		serveImage(w, r, out, "image/jpeg")
		return
	}
	http.NotFound(w, r)
}

// apiPhotoFile registers a transient photo (opened via dialog/drop) so the
// viewer endpoints can serve it without adding it to the library.
func (s *Server) apiPhotoFile(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	abs, err := filepath.Abs(p)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		writeErr(w, 404, "file not found")
		return
	}
	if !photo.IsPhoto(abs) {
		writeErr(w, 415, "unsupported image type")
		return
	}
	it := library.NewPhotoItem("f"+shortHash(abs), abs, st.Size(), st.ModTime().UnixMilli())
	s.addTransient(it)
	writeJSON(w, 200, map[string]any{"item": it})
}

func (s *Server) apiPhotoMeta(w http.ResponseWriter, r *http.Request) {
	it := s.photoItem(r)
	if it == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, 200, map[string]any{
		"id":    it.ID,
		"title": it.Title,
		"path":  it.Path,
		"size":  it.Size,
		"photo": s.photoMeta(it),
	})
}

func (s *Server) apiPhotoMetaSave(w http.ResponseWriter, r *http.Request) {
	it := s.photoItem(r)
	if it == nil {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Artist      string `json:"artist"`
		Copyright   string `json:"copyright"`
		Keywords    string `json:"keywords"`
		Rating      int    `json:"rating"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid payload")
		return
	}
	trim := func(s string, n int) string {
		s = strings.TrimSpace(s)
		if len([]rune(s)) > n {
			s = string([]rune(s)[:n])
		}
		return s
	}
	if body.Rating < 0 {
		body.Rating = 0
	}
	if body.Rating > 5 {
		body.Rating = 5
	}
	ok := s.Lib.UpdatePhoto(it.ID, func(x *library.Item) bool {
		if t := trim(body.Title, 200); t != "" {
			x.Title = t
		}
		x.Photo.Description = trim(body.Description, 2000)
		x.Photo.Artist = trim(body.Artist, 200)
		x.Photo.Copyright = trim(body.Copyright, 300)
		x.Photo.Keywords = trim(body.Keywords, 500)
		x.Photo.Rating = body.Rating
		return true
	})
	var updated *library.Item
	if ok {
		s.Broker.Publish("library", map[string]any{"reason": "photo-meta"})
		updated = s.Lib.Item(it.ID)
	} else {
		// Transient photo opened from disk: keep edits in memory for this session.
		s.trMu.Lock()
		tr := s.transient[it.ID]
		if tr != nil {
			if tr.Photo == nil {
				tr.Photo = &library.PhotoMeta{}
			}
			if t := trim(body.Title, 200); t != "" {
				tr.Title = t
			}
			tr.Photo.Description = trim(body.Description, 2000)
			tr.Photo.Artist = trim(body.Artist, 200)
			tr.Photo.Copyright = trim(body.Copyright, 300)
			tr.Photo.Keywords = trim(body.Keywords, 500)
			tr.Photo.Rating = body.Rating
			updated = tr
		}
		s.trMu.Unlock()
	}
	if updated == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, 200, map[string]any{
		"id":    updated.ID,
		"title": updated.Title,
		"path":  updated.Path,
		"size":  updated.Size,
		"photo": s.photoMeta(updated),
	})
}

var _ = sync.Mutex{}
