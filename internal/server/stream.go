package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"prismplayer/internal/ffmpeg"
)

func serveMediaFile(w http.ResponseWriter, r *http.Request, p string, mime string) {
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	if mime == "" {
		mime = ffmpeg.GuessMime(p)
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}

var proxyClient = &http.Client{
	Timeout: 0,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	},
}

func isHTTPURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

func (s *Server) apiMediaURL(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("u")
	if raw == "" {
		http.Error(w, "u required", http.StatusBadRequest)
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode == "auto" || mode == "" {
		mode = "transcode"
		if isHTTPURL(raw) {
			if probe, err := s.Media.ProbeCached(r.Context(), raw, 3*time.Minute); err == nil {
				ext := extFromProbe(raw, probe)
				if ext != "" && s.Media.CanPlayDirect(probe, ext) {
					mode = "proxy"
				}
			}
		}
	}
	if mode == "proxy" && isHTTPURL(raw) {
		s.proxyURL(w, r, raw)
		return
	}
	s.transcodeURL(w, r, raw)
}

func extFromProbe(raw string, probe *ffmpeg.ProbeResult) string {
	base := strings.ToLower(raw)
	if i := strings.IndexAny(base, "?#"); i >= 0 {
		base = base[:i]
	}
	ext := strings.TrimPrefix(filepath.Ext(base), ".")
	switch ext {
	case "mp4", "m4v", "m4a", "mp3", "flac", "wav", "ogg", "oga", "opus", "webm", "mov":
		return ext
	}
	if probe == nil {
		return ""
	}
	f := strings.ToLower(probe.Format.FormatName)
	switch {
	case f == "mp3":
		return "mp3"
	case f == "flac":
		return "flac"
	case f == "wav":
		return "wav"
	case strings.Contains(f, "ogg"):
		return "ogg"
	case strings.Contains(f, "mp4"):
		return "mp4"
	}
	return ""
}

func (s *Server) proxyURL(w http.ResponseWriter, r *http.Request, raw string) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, raw, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")
	if rg := r.Header.Get("Range"); rg != "" {
		req.Header.Set("Range", rg)
	}
	resp, err := proxyClient.Do(req)
	if err != nil {
		http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	h := w.Header()
	for k, vv := range resp.Header {
		switch strings.ToLower(k) {
		case "connection", "keep-alive", "transfer-encoding", "proxy-authenticate", "proxy-authorization", "te", "trailer", "upgrade", "content-security-policy":
			continue
		}
		for _, v := range vv {
			h.Add(k, v)
		}
	}
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", "application/octet-stream")
	}
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 64*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *Server) transcodeURL(w http.ResponseWriter, r *http.Request, raw string) {
	ff, _, ok := s.FF.Binaries()
	if !ok {
		http.Error(w, "ffmpeg not available", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	probe, _ := s.Media.ProbeCached(ctx, raw, 3*time.Minute)
	hasVideo := false
	if probe != nil {
		if vs := probe.FirstOfType("video"); vs != nil {
			hasVideo = !(vs.Disposition != nil && vs.Disposition["attached_pic"] == 1)
		}
	}

	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	contentType := "audio/mpeg"
	if hasVideo {
		contentType = "video/mp4"
		args = append(args, "-i", raw,
			"-map", "0:v:0", "-map", "0:a:0?",
			"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-crf", "23",
			"-pix_fmt", "yuv420p", "-g", "48", "-keyint_min", "48", "-sc_threshold", "0",
			"-c:a", "aac", "-b:a", "160k", "-ac", "2",
			"-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof",
			"pipe:1")
	} else {
		args = append(args, "-i", raw,
			"-map", "0:a:0", "-vn",
			"-c:a", "libmp3lame", "-b:a", "192k", "-ar", "44100", "-ac", "2",
			"-f", "mp3", "pipe:1")
	}

	cmd := ffmpeg.Command(ctx, ff, args...)
	var stderr limitedErr
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()

	br := bufio.NewReaderSize(stdout, 128*1024)
	first := make([]byte, 64*1024)
	n, rerr := readWithTimeout(br, first, 25*time.Second)
	if n == 0 {
		msg := stderr.String()
		if msg == "" {
			msg = "stream produced no data"
		}
		if rerr == errTimeout {
			msg = "upstream stream timed out"
		}
		http.Error(w, msg, http.StatusBadGateway)
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "no-store")
	h.Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if _, err := w.Write(first[:n]); err != nil {
		return
	}
	if flusher != nil {
		flusher.Flush()
	}
	buf := make([]byte, 64*1024)
	for {
		n, err := br.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

var errTimeout = errors.New("timeout")

func readWithTimeout(r io.Reader, buf []byte, d time.Duration) (int, error) {
	type result struct {
		n   int
		err error
	}
	ch := make(chan result, 1)
	go func() {
		n, err := r.Read(buf)
		ch <- result{n, err}
	}()
	select {
	case res := <-ch:
		return res.n, res.err
	case <-time.After(d):
		return 0, errTimeout
	}
}

type limitedErr struct {
	buf strings.Builder
}

func (l *limitedErr) Write(p []byte) (int, error) {
	if l.buf.Len() < 8192 {
		l.buf.Write(p)
	}
	return len(p), nil
}

func (l *limitedErr) String() string { return strings.TrimSpace(l.buf.String()) }
