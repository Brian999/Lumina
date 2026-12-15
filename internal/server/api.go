package server

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"prismplayer/internal/bgm"
	"prismplayer/internal/config"
	"prismplayer/internal/ffmpeg"
	"prismplayer/internal/library"
	"prismplayer/internal/media"
)

func (s *Server) effectiveLanguage() string {
	st := s.Store.Get()
	if st.Language != "" {
		if n := config.NormaliseLanguage(st.Language); n != "" {
			return n
		}
	}
	return config.SystemLanguage()
}

func (s *Server) apiBootstrap(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Get()
	audio, video := s.Lib.Counts()
	ok, dir, version, lastErr := s.FF.Info()
	scan := s.Scanner.Status()
	writeJSON(w, 200, map[string]any{
		"version":    s.Version,
		"buildDate":  config.AppBuildDate,
		"platform":   "windows",
		"systemLang": config.SystemLanguage(),
		"language":   s.effectiveLanguage(),
		"languages":  config.SupportedLanguages,
		"settings":   st,
		"ffmpeg": map[string]any{
			"ok":      ok,
			"dir":     dir,
			"version": version,
			"error":   lastErr,
		},
		"engine": s.EngineStatus(),
		"counts": map[string]int{"audio": audio, "video": video, "photo": s.Lib.PhotoCount()},
		"paths": map[string]string{
			"config": s.Paths.ConfigDir,
			"cache":  s.Paths.CacheDir,
			"art":    s.Paths.ArtDir,
		},
		"scan":       scan,
		"dev":        s.Dev,
		"mediaBase":  s.mediaBase,
		"mediaToken": s.mediaToken,
		"bgm":        bgm.Tracks(),
	})
}

func (s *Server) apiSettings(w http.ResponseWriter, r *http.Request) {
	next := s.Store.Get()
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeErr(w, 400, "invalid settings payload: "+err.Error())
		return
	}
	// Clear map-valued custom presets before decoding so deleting a saved
	// equalizer preset actually removes it instead of merging with old keys.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		writeErr(w, 400, "invalid settings payload: "+err.Error())
		return
	}
	if eqRaw, ok := raw["eq"]; ok {
		var eqFields map[string]json.RawMessage
		if json.Unmarshal(eqRaw, &eqFields) == nil {
			if _, has := eqFields["custom"]; has {
				next.EQ.Custom = nil
			}
		}
	}
	if err := json.Unmarshal(body, &next); err != nil {
		writeErr(w, 400, "invalid settings payload: "+err.Error())
		return
	}
	next = sanitizeSettings(next)
	if err := s.Store.Set(next); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.Media.SetCacheLimit(next.CacheLimitMB)
	s.Media.SetDecoder(next.Decoder)
	if s.Overlay != nil {
		s.Overlay.SetEnabled(next.OverlayControls)
		s.Overlay.SetOpacity(next.OverlayOpacity)
	}
	s.Broker.Publish("settings", s.Store.Get())
	writeJSON(w, 200, s.Store.Get())
}

func sanitizeSettings(st config.Settings) config.Settings {
	if st.Language != "" {
		if n := config.NormaliseLanguage(st.Language); n != "" {
			st.Language = n
		} else {
			st.Language = ""
		}
	}
	switch st.Theme {
	case "dark", "light", "system":
	default:
		st.Theme = "dark"
	}
	st.Volume = clamp01(st.Volume)
	if st.Volume == 0 && st.Muted {
		// keep
	}
	switch st.Repeat {
	case "off", "all", "one":
	default:
		st.Repeat = "off"
	}
	if st.Speed < 0.25 {
		st.Speed = 0.25
	}
	if st.Speed > 4 {
		st.Speed = 4
	}
	if st.CacheLimitMB < 128 {
		st.CacheLimitMB = 128
	}
	if st.CacheLimitMB > 65536 {
		st.CacheLimitMB = 65536
	}
	if st.SoundEffect == "" || len(st.SoundEffect) > 32 {
		st.SoundEffect = "off"
	}
	if st.OverlayOpacity < 20 || st.OverlayOpacity > 100 {
		st.OverlayOpacity = 85
	}
	if st.ScanIntervalMin < 5 || st.ScanIntervalMin > 360 {
		st.ScanIntervalMin = 15
	}
	if st.PhotoEffect == "" || len(st.PhotoEffect) > 24 {
		st.PhotoEffect = "auto"
	}
	if st.PhotoSlideInt < 1000 || st.PhotoSlideInt > 60000 {
		st.PhotoSlideInt = 4000
	}
	switch st.PhotoBgmMode {
	case "off", "single", "list":
	default:
		st.PhotoBgmMode = "list"
	}
	if st.PhotoBgmVolume < 0 || st.PhotoBgmVolume > 100 {
		st.PhotoBgmVolume = 55
	}
	if st.PhotoBgmTrack == "" || len(st.PhotoBgmTrack) > 32 {
		st.PhotoBgmTrack = "serene"
	}
	if st.PhotoBgmTracks == nil {
		st.PhotoBgmTracks = []string{}
	}
	{
		seen := map[string]bool{}
		out := make([]string, 0, len(st.PhotoBgmTracks))
		for _, id := range st.PhotoBgmTracks {
			id = strings.TrimSpace(id)
			if id == "" || len(id) > 32 || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
			if len(out) >= 16 {
				break
			}
		}
		st.PhotoBgmTracks = out
	}
	switch st.UIStyle {
	case "macos", "ubuntu", "win11", "vista", "win32":
	default:
		st.UIStyle = "win11"
	}
	if st.VideoFit != "cover" && st.VideoFit != "contain" {
		st.VideoFit = "contain"
	}
	if len(st.EQ.Bands) != config.EQBandCount {
		bands := make([]float64, config.EQBandCount)
		copy(bands, st.EQ.Bands)
		st.EQ.Bands = bands
	}
	for i, v := range st.EQ.Bands {
		st.EQ.Bands[i] = clampF(v, -12, 12)
	}
	st.EQ.Preamp = clampF(st.EQ.Preamp, -12, 12)
	st.EQ.Balance = clampF(st.EQ.Balance, -1, 1)
	st.EQ.Custom = config.CleanEQPresets(st.EQ.Custom)
	if st.Subtitles.FontSize < 10 {
		st.Subtitles.FontSize = 10
	}
	if st.Subtitles.FontSize > 96 {
		st.Subtitles.FontSize = 96
	}
	if st.Subtitles.Position < 0 || st.Subtitles.Position > 45 {
		st.Subtitles.Position = 8
	}
	if st.Subtitles.Color == "" {
		st.Subtitles.Color = "#ffffff"
	}
	if st.VisualizerStyle == "" {
		st.VisualizerStyle = "mirror"
	}
	switch st.Decoder {
	case "auto", "software", "nvenc", "qsv", "amf", "d3d11va":
	default:
		st.Decoder = "auto"
	}
	return st
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Server) apiLibrary(w http.ResponseWriter, r *http.Request) {
	items, playlists, folders, lastScan := s.Lib.Snapshot()
	audio, video := s.Lib.Counts()
	writeJSON(w, 200, map[string]any{
		"items":     items,
		"playlists": playlists,
		"folders":   folders,
		"lastScan":  lastScan,
		"counts":    map[string]int{"audio": audio, "video": video, "photo": s.Lib.PhotoCount()},
	})
}

func (s *Server) apiItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it := s.lookupItem(id)
	if it == nil {
		writeErr(w, 404, "item not found")
		return
	}
	writeJSON(w, 200, it)
}

func (s *Server) apiScanBackground(w http.ResponseWriter, r *http.Request) {
	started := s.Scanner.StartBackground()
	writeJSON(w, 200, map[string]any{"started": started})
}

func (s *Server) apiScanStart(w http.ResponseWriter, r *http.Request) {
	started := s.Scanner.Start()
	if started {
		s.Broker.Publish("scan", s.Scanner.Status())
	}
	writeJSON(w, 200, map[string]any{"started": started, "status": s.Scanner.Status()})
}

func (s *Server) apiScanCancel(w http.ResponseWriter, r *http.Request) {
	s.Scanner.Cancel()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiScanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.Scanner.Status())
}

func (s *Server) apiAddFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.Lib.AddFolder(body.Path); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.Broker.Publish("folders", s.Lib.Folders())
	writeJSON(w, 200, map[string]any{"folders": s.Lib.Folders()})
}

// apiRemoveItems removes index entries without deleting files on disk.
func (s *Server) apiRemoveItems(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.IDs) == 0 {
		writeErr(w, 400, "ids required")
		return
	}
	removed := s.Lib.RemoveItems(body.IDs)
	drop := make(map[string]bool, len(body.IDs))
	for _, id := range body.IDs {
		drop[id] = true
	}
	_ = s.Store.Update(func(st *config.Settings) {
		out := st.RecentlyPlayed[:0]
		for _, rec := range st.RecentlyPlayed {
			if !drop[rec.ID] {
				out = append(out, rec)
			}
		}
		st.RecentlyPlayed = out
	})
	s.Broker.Publish("library", map[string]any{"reason": "items-removed", "count": removed})
	s.Broker.Publish("settings", s.Store.Get())
	writeJSON(w, 200, map[string]any{"removed": removed})
}

// apiRestoreExcluded makes previously hidden items eligible for scanning again.
func (s *Server) apiRestoreExcluded(w http.ResponseWriter, r *http.Request) {
	n := s.Lib.RestoreExcluded()
	s.Broker.Publish("library", map[string]any{"reason": "restored", "count": n})
	writeJSON(w, 200, map[string]any{"restored": n})
}

func (s *Server) apiRemoveFolder(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		writeErr(w, 400, "path required")
		return
	}
	if err := s.Lib.RemoveFolder(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.Broker.Publish("folders", s.Lib.Folders())
	s.Broker.Publish("library", map[string]any{"reason": "folder-removed"})
	writeJSON(w, 200, map[string]any{"folders": s.Lib.Folders()})
}

func (s *Server) apiCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	pl, err := s.Lib.CreatePlaylist(body.Name)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.Broker.Publish("playlists", nil)
	writeJSON(w, 200, pl)
}

func (s *Server) apiUpdatePlaylist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name  string   `json:"name"`
		Items []string `json:"items"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	pl, err := s.Lib.UpdatePlaylist(id, body.Name, body.Items)
	if err != nil {
		if errors.Is(err, library.ErrPlaylistNotFound) {
			writeErr(w, 404, err.Error())
		} else {
			writeErr(w, 500, err.Error())
		}
		return
	}
	s.Broker.Publish("playlists", nil)
	writeJSON(w, 200, pl)
}

func (s *Server) apiDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Lib.DeletePlaylist(id); err != nil {
		if errors.Is(err, library.ErrPlaylistNotFound) {
			writeErr(w, 404, err.Error())
		} else {
			writeErr(w, 500, err.Error())
		}
		return
	}
	s.Broker.Publish("playlists", nil)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiPlayItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it := s.lookupItem(id)
	if it == nil {
		writeErr(w, 404, "item not found")
		return
	}
	plan := s.Media.PlanItem(r.Context(), it, s.Store.Get())
	s.applyMediaBase(plan)
	writeJSON(w, 200, plan)
}

func (s *Server) apiPlayFile(w http.ResponseWriter, r *http.Request) {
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
	kind := ffmpeg.KindOf(abs)
	if kind == "" {
		writeErr(w, 415, "unsupported media type")
		return
	}
	it := &library.Item{
		ID:      "f" + shortHash(abs),
		Path:    abs,
		Kind:    kind,
		Size:    st.Size(),
		ModTime: st.ModTime().UnixMilli(),
		Title:   displayName(abs),
		Artist:  "—",
		AddedAt: time.Now().UnixMilli(),
	}
	s.addTransient(it)
	plan := s.Media.PlanItem(r.Context(), it, s.Store.Get())
	s.applyMediaBase(plan)
	writeJSON(w, 200, plan)
}

func (s *Server) apiPlayURL(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("u")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		writeErr(w, 400, "invalid url")
		return
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "rtsp", "rtmp", "mms", "udp", "tcp", "srt", "ftp":
	default:
		writeErr(w, 400, "unsupported url scheme")
		return
	}
	plan := s.Media.PlanURL(r.Context(), raw, s.Store.Get())
	s.applyMediaBase(plan)
	writeJSON(w, 200, plan)
}

func (s *Server) apiProbeURL(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("u")
	if raw == "" {
		writeErr(w, 400, "u required")
		return
	}
	target, pageTitle, _ := media.ResolveEmbeddedMedia(r.Context(), raw)
	probe, err := s.Media.ProbeCached(r.Context(), target, 2*time.Minute)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	info := s.Media.DescribeURL(target, probe)
	if pageTitle != "" {
		info.Title = pageTitle
	}
	writeJSON(w, 200, info)
}

func (s *Server) apiPlayed(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Position float64 `json:"position"`
	}
	_ = decodeJSON(r, &body)
	now := time.Now().UnixMilli()
	s.Lib.MarkPlayed(id, now)
	s.Store.AddRecent(id, body.Position, now)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiPosition(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Position float64 `json:"position"`
	}
	_ = decodeJSON(r, &body)
	s.Store.AddRecent(id, body.Position, time.Now().UnixMilli())
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiClearRecent(w http.ResponseWriter, r *http.Request) {
	s.Store.ClearRecent()
	s.Broker.Publish("settings", s.Store.Get())
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiMediaItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it := s.lookupItem(id)
	if it == nil {
		http.NotFound(w, r)
		return
	}
	v := r.URL.Query().Get("v")
	switch v {
	case "cache":
		if p, ok := s.Media.CachedStream(it); ok {
			serveMediaFile(w, r, p, ffmpeg.GuessMime(p))
			return
		}
		http.Error(w, "not prepared", http.StatusConflict)
	case "orig":
		s.serveOriginal(w, r, it)
	default:
		if p, ok := s.Media.CachedStream(it); ok && it.Kind == "video" {
			serveMediaFile(w, r, p, "video/mp4")
			return
		}
		s.serveOriginal(w, r, it)
	}
}

func (s *Server) serveOriginal(w http.ResponseWriter, r *http.Request, it *library.Item) {
	p, ok := s.Media.OriginalStream(it)
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveMediaFile(w, r, p, ffmpeg.GuessMime(p))
}

func (s *Server) apiMediaFile(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	abs, err := filepath.Abs(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	v := r.URL.Query().Get("v")
	if v == "cache" {
		if it := s.findTransientByPath(abs); it != nil {
			if cp, ok := s.Media.CachedStream(it); ok {
				serveMediaFile(w, r, cp, ffmpeg.GuessMime(cp))
				return
			}
		}
		http.Error(w, "not prepared", http.StatusConflict)
		return
	}
	serveMediaFile(w, r, abs, ffmpeg.GuessMime(abs))
}

func (s *Server) findTransientByPath(p string) *library.Item {
	s.trMu.Lock()
	defer s.trMu.Unlock()
	for _, it := range s.transient {
		if strings.EqualFold(it.Path, p) {
			return it
		}
	}
	// Fall back to a synthetic item so cache paths still resolve.
	st, err := os.Stat(p)
	if err != nil {
		return nil
	}
	kind := ffmpeg.KindOf(p)
	if kind == "" {
		return nil
	}
	it := &library.Item{
		ID: "f" + shortHash(p), Path: p, Kind: kind, Size: st.Size(),
		ModTime: st.ModTime().UnixMilli(), Title: displayName(p),
	}
	s.transient[it.ID] = it
	return it
}

func (s *Server) apiSubs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	src := q.Get("path")
	if src == "" {
		src = q.Get("url")
	}
	track := q.Get("track")
	if src == "" || track == "" {
		writeErr(w, 400, "path/url and track are required")
		return
	}
	if !media.IsRemoteSource(src) {
		if _, err := os.Stat(src); err != nil {
			writeErr(w, 404, "subtitle source not found")
			return
		}
	}
	data, err := s.Media.SubtitleVTT(r.Context(), src, track)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=600")
	_, _ = w.Write(data)
}

func (s *Server) apiArt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it := s.lookupItem(id)
	if it == nil {
		http.NotFound(w, r)
		return
	}
	p := s.Lib.ArtPath(id)
	if _, err := os.Stat(p); err != nil {
		s.artMu.Lock()
		failed := s.artFail[id] == it.ModTime
		s.artMu.Unlock()
		if failed {
			http.NotFound(w, r)
			return
		}
		if s.FF.Available() {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			ok := false
			if it.Kind == "video" {
				ok = s.FF.ExtractVideoThumb(ctx, it.Path, it.Duration, p)
			} else {
				ok = s.FF.ExtractEmbeddedCover(ctx, it.Path, p)
				if !ok {
					ok = s.FF.ExtractFolderCover(filepath.Dir(it.Path), p)
				}
			}
			if !ok {
				s.artMu.Lock()
				s.artFail[id] = it.ModTime
				s.artMu.Unlock()
				http.NotFound(w, r)
				return
			}
			s.artMu.Lock()
			delete(s.artFail, id)
			s.artMu.Unlock()
			s.Lib.SetArt(id, it.ModTime)
		} else {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, p)
}

func (s *Server) apiCapabilities(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Video      []string `json:"video"`
		Audio      []string `json:"audio"`
		Containers []string `json:"containers"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	caps := media.DefaultCaps()
	for _, v := range body.Video {
		caps.Video[v] = true
	}
	for _, v := range body.Audio {
		caps.Audio[v] = true
	}
	for _, v := range body.Containers {
		caps.Containers[v] = true
	}
	s.Media.SetCaps(caps)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) apiLocateFFmpeg(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ok := s.FF.Locate(body.Path, s.exeDir)
	if ok {
		_ = s.Store.Update(func(st *config.Settings) { st.FfmpegPath = body.Path })
	}
	avail, dir, version, lastErr := s.FF.Info()
	s.Broker.Publish("ffmpeg", map[string]any{"ok": avail, "dir": dir, "version": version})
	writeJSON(w, 200, map[string]any{"ok": avail, "dir": dir, "version": version, "error": lastErr})
}

func (s *Server) apiClearCache(w http.ResponseWriter, r *http.Request) {
	ents, _ := os.ReadDir(s.Paths.CacheDir)
	var freed int64
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(s.Paths.CacheDir, e.Name())
		if info, err := e.Info(); err == nil {
			freed += info.Size()
		}
		_ = os.Remove(p)
	}
	_ = os.RemoveAll(s.Paths.CacheDir)
	_ = os.MkdirAll(s.Paths.CacheDir, 0o755)
	s.Media.ResetJobs()
	writeJSON(w, 200, map[string]any{"freed": freed})
}

func shortHash(s string) string {
	sum := sha1.Sum([]byte(strings.ToLower(s)))
	return hex.EncodeToString(sum[:])[:20]
}

func displayName(p string) string {
	base := filepath.Base(p)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return strings.TrimSpace(name)
}

// Suggestion describes a well-known media folder offered by the import dialog.
type Suggestion struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Added  bool   `json:"added"`
}

func (s *Server) apiSuggestions(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	oneDrive := os.Getenv("OneDrive")
	type cand struct{ key, path string }
	var cands []cand
	if home != "" {
		homeCands := []cand{
			{"music", filepath.Join(home, "Music")},
			{"videos", filepath.Join(home, "Videos")},
			{"downloads", filepath.Join(home, "Downloads")},
		}
		if pic := picturesDir(); pic != "" {
			homeCands = append([]cand{{"pictures", pic}}, homeCands...)
		} else {
			homeCands = append([]cand{{"pictures", filepath.Join(home, "Pictures")}}, homeCands...)
		}
		cands = append(cands, homeCands...)
	}
	if oneDrive != "" {
		cands = append(cands,
			cand{"music", filepath.Join(oneDrive, "Music")},
			cand{"pictures", filepath.Join(oneDrive, "Pictures")},
			cand{"videos", filepath.Join(oneDrive, "Videos")},
		)
	}
	folders := s.Lib.Folders()
	out := make([]Suggestion, 0, len(cands))
	seen := map[string]bool{}
	for _, c := range cands {
		if seen[strings.ToLower(c.path)] {
			continue
		}
		seen[strings.ToLower(c.path)] = true
		st, err := os.Stat(c.path)
		if err != nil || !st.IsDir() {
			continue
		}
		added := false
		for _, f := range folders {
			if strings.EqualFold(f, c.path) {
				added = true
				break
			}
		}
		out = append(out, Suggestion{Key: c.key, Path: c.path, Exists: true, Added: added})
	}
	writeJSON(w, 200, map[string]any{"suggestions": out})
}

func (s *Server) apiHardware(w http.ResponseWriter, r *http.Request) {
	decoder, hw := s.Media.HardwareInfo()
	writeJSON(w, 200, map[string]any{
		"decoder":   decoder,
		"checked":   hw.Checked,
		"hwaccels":  hw.Hwaccels,
		"encoders":  hw.Encoders,
		"preferred": hw.Preferred,
	})
}
