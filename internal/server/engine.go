package server

import (
	"context"
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"prismplayer/internal/config"
	"prismplayer/internal/ffmpeg"
)

// engineMu/engine fields live on Server; keep the state in a dedicated type
// so JSON output is stable for the frontend.
type engineProgress struct {
	mu         sync.Mutex
	running    bool
	state      string
	downloaded int64
	total      int64
	percent    int
	errMsg     string
	source     string
}

// EngineStatus is the public media engine state exposed to the UI.
type EngineStatus struct {
	State      string `json:"state"` // ready | downloading | extracting | verifying | error
	Ok         bool   `json:"ok"`
	Dir        string `json:"dir"`
	Version    string `json:"version"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
	Error      string `json:"error"`
	Source     string `json:"source"`
}

// engineDir is where automatically downloaded engines are installed. It lives
// beside the embedded-tool extraction dir so the two never overwrite each other.
func (s *Server) engineDir() string {
	return filepath.Join(s.Paths.ToolsDir, "auto")
}

// EngineStatus returns a snapshot of the media engine state.
func (s *Server) EngineStatus() EngineStatus {
	ok, dir, version, lastErr := s.FF.Info()
	s.engine.mu.Lock()
	st := EngineStatus{
		State:      s.engine.state,
		Downloaded: s.engine.downloaded,
		Total:      s.engine.total,
		Percent:    s.engine.percent,
		Error:      s.engine.errMsg,
		Source:     s.engine.source,
	}
	s.engine.mu.Unlock()
	st.Ok = ok
	if ok {
		if dir != "" {
			st.Dir = dir
		}
		st.Version = version
		if st.State == "" || st.State == "idle" {
			st.State = "ready"
		}
		if st.State == "error" {
			// The embedded/previous engine still works, so hide transient
			// background-update errors from the main status.
			st.State = "ready"
			st.Error = ""
		}
	} else {
		if st.State == "" || st.State == "idle" {
			st.State = "preparing"
		}
		if st.Error == "" {
			st.Error = lastErr
		}
		if st.Dir == "" {
			st.Dir = dir
		}
		st.Version = version
	}
	return st
}

// EnsureEngine automatically prepares a platform-appropriate media engine:
// if none is available it downloads one immediately; in production it also
// refreshes the downloaded engine periodically in the background.
func (s *Server) EnsureEngine() {
	if !s.FF.Available() {
		s.StartEngineDownload(false)
		return
	}
	if s.Dev {
		return
	}
	dir := s.engineDir()
	manifest, ok := ffmpeg.ReadEngineManifest(dir)
	now := time.Now().UTC()
	if ok && !manifest.InstalledAt.IsZero() && now.Sub(manifest.InstalledAt) < 30*24*time.Hour {
		return
	}
	if ok && !manifest.AttemptedAt.IsZero() && now.Sub(manifest.AttemptedAt) < 24*time.Hour {
		return
	}
	s.StartEngineDownload(true)
}

// StartEngineDownload launches the automatic download in the background. It
// returns false when a download is already running.
func (s *Server) StartEngineDownload(force bool) bool {
	s.engine.mu.Lock()
	if s.engine.running {
		s.engine.mu.Unlock()
		return false
	}
	s.engine.running = true
	s.engine.state = "downloading"
	s.engine.downloaded = 0
	s.engine.total = 0
	s.engine.percent = 0
	s.engine.errMsg = ""
	s.engine.source = ""
	s.engine.mu.Unlock()
	go s.runEngineDownload()
	return true
}

func (s *Server) publishEngine() {
	s.Broker.Publish("engine", s.EngineStatus())
}

func (s *Server) runEngineDownload() {
	defer func() {
		s.engine.mu.Lock()
		s.engine.running = false
		s.engine.mu.Unlock()
	}()
	dir := s.engineDir()
	log.Printf("media engine: downloading suitable build into %s", dir)
	s.publishEngine()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var lastPublish time.Time
	lastPhase := ""
	manifest, err := ffmpeg.AutoDownload(ctx, dir, func(p ffmpeg.DownloadProgress) {
		phaseChanged := p.Phase != lastPhase
		now := time.Now()
		if !phaseChanged && now.Sub(lastPublish) < 250*time.Millisecond && p.Phase == "download" {
			return
		}
		lastPhase = p.Phase
		lastPublish = now
		s.engine.mu.Lock()
		switch p.Phase {
		case "download":
			s.engine.state = "downloading"
		case "extract":
			s.engine.state = "extracting"
		case "verify":
			s.engine.state = "verifying"
		case "done":
			s.engine.state = "verifying"
		}
		s.engine.downloaded = p.Downloaded
		s.engine.total = p.Total
		s.engine.percent = p.Percent
		s.engine.mu.Unlock()
		s.publishEngine()
	})
	if err != nil {
		log.Printf("media engine: automatic download failed: %v", err)
		s.engine.mu.Lock()
		s.engine.state = "error"
		s.engine.errMsg = err.Error()
		s.engine.mu.Unlock()
		s.publishEngine()
		return
	}
	if !s.FF.Locate(dir, s.exeDir) {
		_, _, _, lastErr := s.FF.Info()
		log.Printf("media engine: downloaded tools could not be activated: %s", lastErr)
		s.engine.mu.Lock()
		s.engine.state = "error"
		s.engine.errMsg = lastErr
		s.engine.mu.Unlock()
		s.publishEngine()
		return
	}
	_ = s.Store.Update(func(st *config.Settings) { st.FfmpegPath = dir })
	s.engine.mu.Lock()
	s.engine.state = "ready"
	s.engine.percent = 100
	s.engine.source = manifest.Source
	s.engine.errMsg = ""
	s.engine.mu.Unlock()
	_, _, ver, _ := s.FF.Info()
	log.Printf("media engine: downloaded %s ready (%s)", ver, dir)
	s.publishEngine()
	s.Broker.Publish("ffmpeg", map[string]any{"ok": true, "dir": dir, "version": ver})
}

func (s *Server) apiEngine(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.EngineStatus())
}

func (s *Server) apiEngineDownload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Force bool `json:"force"`
	}
	_ = decodeJSON(r, &body)
	started := s.StartEngineDownload(body.Force)
	writeJSON(w, 200, map[string]any{"started": started, "engine": s.EngineStatus()})
}
