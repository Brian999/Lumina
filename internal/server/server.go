package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"prismplayer/internal/bgm"
	"prismplayer/internal/config"
	"prismplayer/internal/ffmpeg"
	"prismplayer/internal/library"
	"prismplayer/internal/media"
	"prismplayer/internal/overlay"
)

// Server exposes the HTTP API, media streams and the static UI.
type Server struct {
	Version string
	Paths   config.Paths
	Store   *config.Store
	Lib     *library.Library
	Scanner *library.Scanner
	Media   *media.Manager
	FF      *ffmpeg.FFmpeg
	Web     fs.FS
	Dev     bool
	Broker  *Broker
	Dialogs DialogProvider

	exeDir string

	trMu      sync.Mutex
	transient map[string]*library.Item

	artMu   sync.Mutex
	artFail map[string]int64

	mediaBase  string
	mediaToken string

	bgmMu    sync.Mutex
	bgmFS    fs.FS
	bgmCache map[string][]byte

	engine engineProgress

	startedAt    time.Time
	readyOnce    sync.Once
	onReady      func()
	Overlay      *overlay.Controller
	OnHide       func()
	OnFullscreen func(bool)
}

// New creates a server. webFS should contain index.html at its root.
func New(version string, paths config.Paths, store *config.Store, lib *library.Library,
	scanner *library.Scanner, mgr *media.Manager, ff *ffmpeg.FFmpeg, webFS fs.FS, dev bool, exeDir string) *Server {
	s := &Server{
		Version:   version,
		Paths:     paths,
		Store:     store,
		Lib:       lib,
		Scanner:   scanner,
		Media:     mgr,
		FF:        ff,
		Web:       webFS,
		Dev:       dev,
		Broker:    NewBroker(),
		exeDir:    exeDir,
		transient: map[string]*library.Item{},
		artFail:   map[string]int64{},
		startedAt: time.Now(),
	}
	scanner.OnEvent(func(p library.Progress) {
		s.Broker.Publish("scan", p)
		if p.Phase == "done" {
			s.Broker.Publish("library", map[string]any{"reason": "scan"})
		}
	})
	mgr.OnEvent(func(kind string, payload any) {
		s.Broker.Publish(kind, payload)
	})
	return s
}

// SetOnReady registers the callback that reveals the desktop window once the
// first UI frame has painted.
func (s *Server) SetOnReady(fn func()) {
	s.onReady = fn
}

// SetOverlay connects the floating playback controller.
func (s *Server) SetOverlay(ov *overlay.Controller) {
	s.Overlay = ov
}

// SetBGM registers the embedded slideshow music filesystem. The files are
// expected under assets/bgm/*.ogg.
func (s *Server) SetBGM(fsys fs.FS) {
	sub, err := fs.Sub(fsys, "assets/bgm")
	if err != nil {
		return
	}
	s.bgmMu.Lock()
	s.bgmFS = sub
	s.bgmCache = map[string][]byte{}
	s.bgmMu.Unlock()
}

// apiBGM serves one embedded background music track with Range support.
func (s *Server) apiBGM(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := bgm.Find(id); !ok {
		http.NotFound(w, r)
		return
	}
	s.bgmMu.Lock()
	fsys := s.bgmFS
	data := s.bgmCache[id]
	if data == nil && fsys != nil {
		if b, err := fs.ReadFile(fsys, id+".ogg"); err == nil && len(b) > 0 {
			data = b
			s.bgmCache[id] = b
		}
	}
	s.bgmMu.Unlock()
	if len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/ogg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, id+".ogg", time.Time{}, bytes.NewReader(data))
}

// SetWindowHider registers the "hide to tray" action.
func (s *Server) SetWindowHider(fn func()) {
	s.OnHide = fn
}

// SetFullscreen registers the native fullscreen toggle.
func (s *Server) SetFullscreen(fn func(bool)) {
	s.OnFullscreen = fn
}

// apiWindowFullscreen enters or leaves true borderless fullscreen.
func (s *Server) apiWindowFullscreen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid fullscreen payload")
		return
	}
	if s.OnFullscreen != nil {
		go s.OnFullscreen(body.On)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "on": body.On})
}

// apiOverlayState receives the current playback summary from the UI.
func (s *Server) apiOverlayState(w http.ResponseWriter, r *http.Request) {
	var st overlay.State
	if err := decodeJSON(r, &st); err != nil {
		writeErr(w, 400, "invalid overlay state")
		return
	}
	if s.Overlay != nil {
		s.Overlay.SetState(st)
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// apiWindowHide hides the main window (minimise to tray).
func (s *Server) apiWindowHide(w http.ResponseWriter, r *http.Request) {
	if s.OnHide != nil {
		go s.OnHide()
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiReady(w http.ResponseWriter, r *http.Request) {
	s.readyOnce.Do(func() {
		if s.onReady != nil {
			go s.onReady()
		}
	})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) applyMediaBase(p *media.Plan) {
	if p == nil {
		return
	}
	p.StreamURL = s.WithMediaToken(p.StreamURL)
	p.Art = s.WithMediaToken(p.Art)
}

// SetMediaBase configures the loopback media origin used in production. Media
// elements cannot use the wails:// asset server because it buffers responses,
// so large streams are served by a tiny HTTP server on 127.0.0.1.
func (s *Server) SetMediaBase(base, token string) {
	s.mediaBase = strings.TrimRight(base, "/")
	s.mediaToken = token
}

// MediaHandler exposes only the streaming endpoints, guarded by a random token.
func (s *Server) MediaHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/media/item/{id}", s.apiMediaItem)
	mux.HandleFunc("GET /api/media/file", s.apiMediaFile)
	mux.HandleFunc("GET /api/media/url", s.apiMediaURL)
	mux.HandleFunc("GET /api/subs", s.apiSubs)
	mux.HandleFunc("GET /api/art/{id}", s.apiArt)
	mux.HandleFunc("GET /api/bgm/{id}", s.apiBGM)
	mux.HandleFunc("GET /api/events", s.Broker.ServeHTTP)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.mediaToken != "" && r.URL.Query().Get("k") != s.mediaToken {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
		h.Set("Cross-Origin-Resource-Policy", "cross-origin")
		mux.ServeHTTP(w, r)
	})
}

// WithMediaToken rewrites a relative media URL so it targets the loopback origin.
func (s *Server) WithMediaToken(u string) string {
	if u == "" || s.mediaBase == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	return s.mediaBase + u + sep + "k=" + s.mediaToken
}

// Handler builds the root HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/bootstrap", s.apiBootstrap)
	mux.HandleFunc("POST /api/settings", s.apiSettings)
	mux.HandleFunc("GET /api/library", s.apiLibrary)
	mux.HandleFunc("GET /api/item/{id}", s.apiItem)
	mux.HandleFunc("POST /api/scan", s.apiScanStart)
	mux.HandleFunc("POST /api/scan/background", s.apiScanBackground)
	mux.HandleFunc("POST /api/scan/cancel", s.apiScanCancel)
	mux.HandleFunc("GET /api/scan/status", s.apiScanStatus)
	mux.HandleFunc("POST /api/folders", s.apiAddFolder)
	mux.HandleFunc("POST /api/library/remove", s.apiRemoveItems)
	mux.HandleFunc("POST /api/library/restore", s.apiRestoreExcluded)
	mux.HandleFunc("POST /api/dialog/folder", s.apiChooseFolder)
	mux.HandleFunc("POST /api/dialog/file", s.apiChooseFile)
	mux.HandleFunc("POST /api/ready", s.apiReady)
	mux.HandleFunc("POST /api/overlay/state", s.apiOverlayState)
	mux.HandleFunc("POST /api/window/hide", s.apiWindowHide)
	mux.HandleFunc("POST /api/window/fullscreen", s.apiWindowFullscreen)
	mux.HandleFunc("GET /api/suggestions", s.apiSuggestions)
	mux.HandleFunc("DELETE /api/folders", s.apiRemoveFolder)
	mux.HandleFunc("POST /api/playlists", s.apiCreatePlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}", s.apiUpdatePlaylist)
	mux.HandleFunc("DELETE /api/playlists/{id}", s.apiDeletePlaylist)
	mux.HandleFunc("GET /api/play/item/{id}", s.apiPlayItem)
	mux.HandleFunc("GET /api/play/file", s.apiPlayFile)
	mux.HandleFunc("GET /api/play/url", s.apiPlayURL)
	mux.HandleFunc("GET /api/url/probe", s.apiProbeURL)
	mux.HandleFunc("POST /api/played/{id}", s.apiPlayed)
	mux.HandleFunc("POST /api/position/{id}", s.apiPosition)
	mux.HandleFunc("POST /api/recent/clear", s.apiClearRecent)
	mux.HandleFunc("GET /api/media/item/{id}", s.apiMediaItem)
	mux.HandleFunc("GET /api/media/file", s.apiMediaFile)
	mux.HandleFunc("GET /api/media/url", s.apiMediaURL)
	mux.HandleFunc("GET /api/subs", s.apiSubs)
	mux.HandleFunc("GET /api/art/{id}", s.apiArt)
	mux.HandleFunc("GET /api/photo/thumb/{id}", s.apiPhotoThumb)
	mux.HandleFunc("GET /api/photo/file", s.apiPhotoFile)
	mux.HandleFunc("GET /api/photo/preview/{id}", s.apiPhotoPreview)
	mux.HandleFunc("GET /api/photo/tile/{id}", s.apiPhotoTile)
	mux.HandleFunc("GET /api/photo/meta/{id}", s.apiPhotoMeta)
	mux.HandleFunc("POST /api/photo/meta/{id}", s.apiPhotoMetaSave)
	mux.HandleFunc("GET /api/bgm/{id}", s.apiBGM)
	mux.HandleFunc("GET /api/events", s.Broker.ServeHTTP)
	mux.HandleFunc("POST /api/capabilities", s.apiCapabilities)
	mux.HandleFunc("POST /api/client-log", s.apiClientLog)
	mux.HandleFunc("POST /api/ffmpeg/locate", s.apiLocateFFmpeg)
	mux.HandleFunc("GET /api/engine", s.apiEngine)
	mux.HandleFunc("POST /api/engine/download", s.apiEngineDownload)
	mux.HandleFunc("GET /api/hardware", s.apiHardware)
	mux.HandleFunc("GET /api/system", s.apiSystem)
	mux.HandleFunc("GET /api/associations", s.apiAssociations)
	mux.HandleFunc("POST /api/associations", s.apiAssociationsApply)
	mux.HandleFunc("POST /api/share/files", s.apiShareFiles)
	mux.HandleFunc("POST /api/share/text", s.apiCopyText)
	mux.HandleFunc("POST /api/cache/clear", s.apiClearCache)
	mux.HandleFunc("GET /api/health", s.apiHealth)
	mux.HandleFunc("/", s.static)

	return recoverMiddleware(s.withLogging(gzipIfWanted(mux)))
}

// recoverMiddleware keeps a handler panic from crashing the app and records it.
func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if s.Dev || sw.code >= 400 {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.code, time.Since(start).Truncate(time.Millisecond))
		}
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	zw          *gzip.Writer
	wroteHeader bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if !g.wroteHeader {
		g.wroteHeader = true
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	return g.zw.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	_ = g.zw.Flush()
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func gzipIfWanted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		skip := !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			!strings.HasPrefix(p, "/api/") ||
			p == "/api/events" ||
			strings.HasPrefix(p, "/api/media/") ||
			p == "/api/subs"
		if skip {
			next.ServeHTTP(w, r)
			return
		}
		zw := gzip.NewWriter(w)
		defer zw.Close()
		gw := &gzipResponseWriter{ResponseWriter: w, zw: zw}
		next.ServeHTTP(gw, r)
	})
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	name := strings.TrimPrefix(clean, "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.Web, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := contentTypeFor(name)
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", itoa(len(data)))
		return
	}
	_, _ = w.Write(data)
}

func itoa(n int) string { return strconv.Itoa(n) }

var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".map":   "application/json",
	".txt":   "text/plain; charset=utf-8",
	".vtt":   "text/vtt; charset=utf-8",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".mp3":   "audio/mpeg",
	".flac":  "audio/flac",
	".m4a":   "audio/mp4",
	".wav":   "audio/wav",
}

func contentTypeFor(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if ct, ok := contentTypes[ext]; ok {
		return ct
	}
	return "application/octet-stream"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	return dec.Decode(v)
}

// OpenPath asks the UI to play a local file (drag & drop, "open with", second instance).
func (s *Server) OpenPath(p string) {
	if strings.TrimSpace(p) == "" {
		return
	}
	s.Broker.Publish("open", map[string]any{"path": p})
}

func (s *Server) addTransient(it *library.Item) {
	s.trMu.Lock()
	if len(s.transient) > 80 {
		for k := range s.transient {
			delete(s.transient, k)
			break
		}
	}
	s.transient[it.ID] = it
	s.trMu.Unlock()
}

func (s *Server) lookupItem(id string) *library.Item {
	if it := s.Lib.Item(id); it != nil {
		return it
	}
	s.trMu.Lock()
	defer s.trMu.Unlock()
	return s.transient[id]
}

// apiClientLog records frontend runtime errors in the application log.
func (s *Server) apiClientLog(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Message string `json:"message"`
		Source  string `json:"source"`
		Stack   string `json:"stack"`
	}
	_ = decodeJSON(r, &body)
	if len(body.Message) > 2000 {
		body.Message = body.Message[:2000]
	}
	if len(body.Stack) > 4000 {
		body.Stack = body.Stack[:4000]
	}
	log.Printf("client-error: %s (%s) %s", body.Message, body.Source, body.Stack)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"version": s.Version,
		"uptime":  int(time.Since(s.startedAt).Seconds()),
	})
}
