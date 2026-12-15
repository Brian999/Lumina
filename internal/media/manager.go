package media

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"prismplayer/internal/config"
	"prismplayer/internal/ffmpeg"
	"prismplayer/internal/library"
)

// Caps describes what the embedded browser engine can decode natively.
type Caps struct {
	Video      map[string]bool `json:"video"`
	Audio      map[string]bool `json:"audio"`
	Containers map[string]bool `json:"containers"`
}

// DefaultCaps returns conservative Chromium/WebView2 capabilities.
func DefaultCaps() Caps {
	return Caps{
		Video: map[string]bool{"h264": true, "vp8": true, "vp9": true, "av1": true, "theora": false, "hevc": false},
		Audio: map[string]bool{
			"aac": true, "mp3": true, "flac": true, "opus": true, "vorbis": true,
			"pcm_s16le": true, "pcm_s24le": true, "pcm_s32le": true, "pcm_f32le": true, "pcm_u8": true,
		},
		Containers: map[string]bool{
			"mp4": true, "m4a": true, "mov": true, "webm": true, "ogg": true, "oga": true,
			"mp3": true, "flac": true, "wav": true, "opus": true, "m4v": true,
		},
	}
}

// SubtitleTrack is a selectable subtitle source for a playing item.
type SubtitleTrack struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Lang    string `json:"lang"`
	Kind    string `json:"kind"` // embedded | external
	Default bool   `json:"default"`
}

// Plan is what the UI needs to start or observe playback.
type Plan struct {
	Session    string          `json:"session"`
	Kind       string          `json:"kind"` // audio | video
	Title      string          `json:"title"`
	Artist     string          `json:"artist"`
	Album      string          `json:"album"`
	Art        string          `json:"art,omitempty"`
	Duration   float64         `json:"duration"`
	State      string          `json:"state"` // ready | preparing | error
	Progress   float64         `json:"progress"`
	Message    string          `json:"message,omitempty"`
	StreamURL  string          `json:"streamUrl,omitempty"`
	Direct     bool            `json:"direct"`
	Live       bool            `json:"live"`
	VideoCodec string          `json:"videoCodec"`
	AudioCodec string          `json:"audioCodec"`
	Width      int             `json:"width"`
	Height     int             `json:"height"`
	Subtitles  []SubtitleTrack `json:"subtitles"`
	Source     string          `json:"source"`
	ResumeAt   float64         `json:"resumeAt"`
}

type job struct {
	key     string
	state   string
	pct     float64
	err     string
	out     string
	mime    string
	dur     float64
	done    chan struct{}
	started time.Time
	title   string
}

// Manager owns playback preparation, caching and subtitle extraction.
type Manager struct {
	ff           *ffmpeg.FFmpeg
	lib          *library.Library
	paths        config.Paths
	mu           sync.Mutex
	jobs         map[string]*job
	caps         Caps
	onEvent      func(kind string, payload any)
	probes       map[string]probeEntry
	probeMu      sync.Mutex
	cacheLimitMB int
	hw           ffmpeg.Hardware
	decoder      string
}

type probeEntry struct {
	probe *ffmpeg.ProbeResult
	at    time.Time
}

// NewManager creates a playback manager.
func NewManager(ff *ffmpeg.FFmpeg, lib *library.Library, paths config.Paths) *Manager {
	return &Manager{
		ff:           ff,
		lib:          lib,
		paths:        paths,
		jobs:         map[string]*job{},
		caps:         DefaultCaps(),
		probes:       map[string]probeEntry{},
		cacheLimitMB: 4096,
		decoder:      "auto",
	}
}

// SetDecoder selects the video decoder preference.
func (m *Manager) SetDecoder(mode string) {
	switch mode {
	case "auto", "software", "nvenc", "qsv", "amf", "d3d11va":
	default:
		mode = "auto"
	}
	m.mu.Lock()
	m.decoder = mode
	m.mu.Unlock()
}

// SetHardware stores detected hardware acceleration capabilities.
func (m *Manager) SetHardware(hw ffmpeg.Hardware) {
	m.mu.Lock()
	m.hw = hw
	m.mu.Unlock()
}

// HardwareInfo returns the decoder preference and detected capabilities.
func (m *Manager) HardwareInfo() (string, ffmpeg.Hardware) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.decoder, m.hw
}

// DetectHardware probes ffmpeg for hardware decoders/encoders (slow).
func (m *Manager) DetectHardware() {
	hw := m.ff.DetectHardware(context.Background())
	m.SetHardware(hw)
}

// SetCacheLimit updates the transcode cache size limit in megabytes.
func (m *Manager) SetCacheLimit(mb int) {
	if mb < 128 {
		mb = 128
	}
	m.mu.Lock()
	m.cacheLimitMB = mb
	m.mu.Unlock()
}

// SetCaps replaces browser capabilities (reported by the frontend).
func (m *Manager) SetCaps(c Caps) {
	merged := DefaultCaps()
	for k, v := range c.Video {
		merged.Video[k] = v
	}
	for k, v := range c.Audio {
		merged.Audio[k] = v
	}
	for k, v := range c.Containers {
		merged.Containers[k] = v
	}
	m.mu.Lock()
	m.caps = merged
	m.mu.Unlock()
}

// OnEvent registers a server-sent-event sink.
func (m *Manager) OnEvent(fn func(kind string, payload any)) {
	m.mu.Lock()
	m.onEvent = fn
	m.mu.Unlock()
}

func (m *Manager) emit(kind string, payload any) {
	m.mu.Lock()
	cb := m.onEvent
	m.mu.Unlock()
	if cb != nil {
		cb(kind, payload)
	}
}

// ProbeCached probes and memoises results for a minute.
func (m *Manager) ProbeCached(ctx context.Context, target string, ttl time.Duration) (*ffmpeg.ProbeResult, error) {
	key := target
	m.probeMu.Lock()
	if e, ok := m.probes[key]; ok && time.Since(e.at) < ttl {
		m.probeMu.Unlock()
		return e.probe, nil
	}
	m.probeMu.Unlock()
	p, err := m.ff.Probe(ctx, target, 25*time.Second)
	if err != nil {
		return nil, err
	}
	m.probeMu.Lock()
	if len(m.probes) > 256 {
		m.probes = map[string]probeEntry{}
	}
	m.probes[key] = probeEntry{probe: p, at: time.Now()}
	m.probeMu.Unlock()
	return p, nil
}

func extKey(path string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}

// nativePlayable reports whether the browser can play this file without transcoding.
func (m *Manager) nativePlayable(kind string, probe *ffmpeg.ProbeResult, path string) bool {
	if probe == nil {
		return false
	}
	m.mu.Lock()
	caps := m.caps
	m.mu.Unlock()

	ext := extKey(path)
	if !caps.Containers[ext] {
		return false
	}
	as := probe.FirstOfType("audio")
	vs := probe.FirstOfType("video")
	hasRealVideo := vs != nil && !(vs.Disposition != nil && vs.Disposition["attached_pic"] == 1)
	if kind == "video" {
		if !hasRealVideo {
			return false
		}
		if !caps.Video[vs.CodecName] {
			return false
		}
		// WebM/VP9 in MP4 is not supported by Chromium; be strict.
		if ext == "mp4" || ext == "m4v" || ext == "mov" {
			if vs.CodecName != "h264" && vs.CodecName != "av1" {
				return false
			}
			if as != nil && !caps.Audio[as.CodecName] {
				return false
			}
			if as != nil && as.CodecName == "aac" && as.Profile != "" && strings.Contains(strings.ToLower(as.Profile), "he") {
				return false // HE-AAC in MP4 is fine, but be safe with xHE
			}
		}
		if ext == "webm" {
			if vs.CodecName == "h264" {
				return false
			}
			if as != nil && !caps.Audio[as.CodecName] {
				return false
			}
		}
		return true
	}
	// Audio item.
	if as == nil {
		return false
	}
	if !caps.Audio[as.CodecName] {
		return false
	}
	if as.CodecName == "aac" && ext != "m4a" && ext != "mp4" {
		return false
	}
	if ext == "wav" && as.CodecName == "pcm_s16be" {
		return false
	}
	return true
}

// CanPlayDirect reports whether a probed remote stream can be proxied as-is.
func (m *Manager) CanPlayDirect(probe *ffmpeg.ProbeResult, ext string) bool {
	if probe == nil || ext == "" {
		return false
	}
	kind := "audio"
	if vs := probe.FirstOfType("video"); vs != nil {
		if !(vs.Disposition != nil && vs.Disposition["attached_pic"] == 1) {
			kind = "video"
		}
	}
	return m.nativePlayable(kind, probe, "media."+ext)
}

// CacheKey derives a stable cache key for transcoded output.
func (m *Manager) CacheKey(it *library.Item) string {
	h := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%d|%s|v3", strings.ToLower(it.Path), it.Size, it.ModTime, it.Kind)))
	return hex.EncodeToString(h[:])[:24]
}

func (m *Manager) cachedPath(it *library.Item) (string, string, bool) {
	key := m.CacheKey(it)
	for _, ext := range []string{".mp4", ".m4a", ".flac"} {
		p := filepath.Join(m.paths.CacheDir, key+ext)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p, mimeForExt(ext), true
		}
	}
	return "", "", false
}

func mimeForExt(ext string) string {
	switch ext {
	case ".mp4":
		return "video/mp4"
	case ".m4a":
		return "audio/mp4"
	case ".flac":
		return "audio/flac"
	}
	return "application/octet-stream"
}

// PlanItem builds a play plan for a library item, starting preparation if needed.
func (m *Manager) PlanItem(ctx context.Context, it *library.Item, settings config.Settings) *Plan {
	plan := &Plan{
		Session:    "item:" + it.ID,
		Kind:       it.Kind,
		Title:      it.Title,
		Artist:     it.Artist,
		Album:      it.Album,
		Duration:   it.Duration,
		State:      "ready",
		Source:     "item",
		Subtitles:  []SubtitleTrack{},
		VideoCodec: it.VideoCodec,
		AudioCodec: it.AudioCodec,
		Width:      it.Width,
		Height:     it.Height,
	}
	if it.HasArt {
		plan.Art = "/api/art/" + it.ID
	}
	probe, err := m.ProbeCached(ctx, it.Path, 2*time.Minute)
	if err != nil {
		plan.State = "error"
		plan.Message = err.Error()
		return plan
	}
	plan.Duration = probe.Duration()
	plan.Subtitles = m.subtitleTracks(it, probe)

	if settings.ResumePlayback {
		for _, rec := range settings.RecentlyPlayed {
			if rec.ID == it.ID && rec.Position > 5 && (plan.Duration <= 0 || rec.Position < plan.Duration-10) {
				plan.ResumeAt = rec.Position
				break
			}
		}
	}
	if m.nativePlayable(it.Kind, probe, it.Path) {
		plan.Direct = true
		plan.StreamURL = "/api/media/item/" + it.ID + "?v=orig"
		return plan
	}
	if p, _, ok := m.cachedPath(it); ok {
		plan.StreamURL = "/api/media/item/" + it.ID + "?v=cache"
		plan.Direct = true
		_ = p
		return plan
	}
	// Start background preparation.
	j := m.startPrepare(it, probe)
	m.mu.Lock()
	switch j.state {
	case "done":
		if _, err := os.Stat(j.out); err == nil {
			plan.State = "ready"
			plan.StreamURL = "/api/media/item/" + it.ID + "?v=cache"
			plan.Direct = true
		} else {
			plan.State = "preparing"
		}
	case "error":
		plan.State = "error"
		plan.Message = j.err
	default:
		plan.State = "preparing"
		plan.Progress = j.pct
	}
	m.mu.Unlock()
	return plan
}

// PlanResume is a no-op hook kept for future resume support; the UI handles it.
func (p *Plan) PlanResume(string) {}

func (m *Manager) startPrepare(it *library.Item, probe *ffmpeg.ProbeResult) *job {
	key := m.CacheKey(it)
	m.mu.Lock()
	if j, ok := m.jobs[key]; ok {
		if j.state == "running" {
			m.mu.Unlock()
			return j
		}
		if j.state == "done" {
			if _, err := os.Stat(j.out); err == nil {
				m.mu.Unlock()
				return j
			}
		}
	}
	j := &job{key: key, state: "running", done: make(chan struct{}), started: time.Now(), title: it.Title}
	m.jobs[key] = j
	m.mu.Unlock()

	go func() {
		defer close(j.done)
		out, mime, dur, err := m.transcode(it, probe, j)
		m.mu.Lock()
		if err != nil {
			j.state = "error"
			j.err = err.Error()
		} else {
			j.state = "done"
			j.out = out
			j.mime = mime
			j.dur = dur
			j.pct = 100
		}
		m.mu.Unlock()
		m.emit("prepared", map[string]any{
			"session": "item:" + it.ID,
			"ok":      err == nil,
			"error":   j.err,
			"pct":     j.pct,
		})
	}()
	return j
}

// ResetJobs forgets all transcode jobs (used after clearing the cache).
func (m *Manager) ResetJobs() {
	m.mu.Lock()
	m.jobs = map[string]*job{}
	m.mu.Unlock()
}

func (m *Manager) transcode(it *library.Item, probe *ffmpeg.ProbeResult, j *job) (string, string, float64, error) {
	total := probe.Duration()
	key := m.CacheKey(it)
	as := probe.FirstOfType("audio")
	vs := probe.FirstOfType("video")
	hasVideo := vs != nil && !(vs.Disposition != nil && vs.Disposition["attached_pic"] == 1) && it.Kind == "video"

	progress := func(p ffmpeg.RunProgress) {
		m.mu.Lock()
		if p.Percent > j.pct {
			j.pct = p.Percent
		}
		pct := j.pct
		if pct > 99 {
			pct = 99
		}
		m.mu.Unlock()
		if p.Percent > 0 {
			m.emit("prepare", map[string]any{"session": "item:" + it.ID, "pct": pct, "state": "running"})
		}
	}

	if hasVideo {
		out := filepath.Join(m.paths.CacheDir, key+".mp4")
		part := out + ".part"
		args, hwUsed := m.buildVideoArgs(it, as, vs, part, false)
		err := m.ff.Run(context.Background(), args, total, progress)
		if err != nil && hwUsed {
			_ = os.Remove(part)
			args, _ = m.buildVideoArgs(it, as, vs, part, true)
			err = m.ff.Run(context.Background(), args, total, progress)
		}
		if err != nil {
			_ = os.Remove(part)
			return "", "", 0, err
		}
		if err := finishOutput(part, out); err != nil {
			return "", "", 0, err
		}
		m.cleanupCache()
		return out, "video/mp4", total, nil
	}

	// Audio-only sources: transcode to a browser friendly container.
	lossless := false
	if as != nil {
		switch as.CodecName {
		case "flac", "alac", "wav", "pcm_s16le", "pcm_s24le", "pcm_s32le", "pcm_f32le", "pcm_s16be", "pcm_s24be", "wmalossless", "ape", "tta":
			lossless = true
		}
	}
	var out, part, mime string
	var args []string
	if lossless {
		out = filepath.Join(m.paths.CacheDir, key+".flac")
		part = out + ".part"
		mime = "audio/flac"
		args = []string{"-y", "-i", it.Path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "flac", "-compression_level", "4"}
		if as != nil && as.Channels > 2 {
			args = append(args, "-ac", "2")
		}
		args = append(args, "-f", "flac", part)
	} else {
		out = filepath.Join(m.paths.CacheDir, key+".m4a")
		part = out + ".part"
		mime = "audio/mp4"
		args = []string{"-y", "-i", it.Path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "aac", "-b:a", "256k"}
		if as != nil && as.Channels > 2 {
			args = append(args, "-ac", "2")
		}
		args = append(args, "-f", "mp4", "-movflags", "+faststart", part)
	}
	if err := m.ff.Run(context.Background(), args, total, progress); err != nil {
		_ = os.Remove(part)
		return "", "", 0, err
	}
	if err := finishOutput(part, out); err != nil {
		return "", "", 0, err
	}
	m.cleanupCache()
	return out, mime, total, nil
}

func finishOutput(part, out string) error {
	st, err := os.Stat(part)
	if err != nil || st.Size() == 0 {
		_ = os.Remove(part)
		return errors.New("transcode produced no output")
	}
	if err := os.Rename(part, out); err != nil {
		_ = os.Remove(part)
		return err
	}
	return nil
}

// videoEncoderPlan decides between hardware and software encoding based on the
// user preference and the detected drivers.
func (m *Manager) videoEncoderPlan(forceSoftware bool) (string, []string, bool) {
	m.mu.Lock()
	hw := m.hw
	mode := m.decoder
	m.mu.Unlock()
	if mode == "" {
		mode = "auto"
	}
	libArgs := []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-pix_fmt", "yuv420p", "-profile:v", "high", "-level", "4.1"}
	if forceSoftware || mode == "software" {
		return "libx264", libArgs, false
	}
	hwDecode := hw.HasHwaccel("d3d11va")
	cand := ""
	switch mode {
	case "nvenc":
		cand = "nvenc"
	case "qsv":
		cand = "qsv"
	case "amf":
		cand = "amf"
	default: // auto, d3d11va
		cand = hw.Preferred
	}
	if cand == "" || !hw.HasEncoder(cand) {
		return "libx264", libArgs, hwDecode
	}
	switch cand {
	case "nvenc":
		return "nvenc", []string{"-c:v", "h264_nvenc", "-preset", "slow", "-rc", "vbr_hq", "-cq", "21", "-b:v", "0", "-pix_fmt", "yuv420p"}, hwDecode
	case "qsv":
		return "qsv", []string{"-c:v", "h264_qsv", "-preset", "medium", "-global_quality", "23", "-pix_fmt", "yuv420p"}, hwDecode
	case "amf":
		return "amf", []string{"-c:v", "h264_amf", "-quality", "balanced", "-rc", "cqp", "-qp_i", "22", "-qp_p", "24", "-qp_b", "24", "-pix_fmt", "yuv420p"}, hwDecode
	}
	return "libx264", libArgs, hwDecode
}

func (m *Manager) buildVideoArgs(it *library.Item, as, vs *ffmpeg.Stream, outPath string, forceSoftware bool) ([]string, bool) {
	// Already H.264: copy the video stream and only fix audio/container.
	if vs != nil && vs.CodecName == "h264" {
		args := []string{"-y", "-i", it.Path, "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn", "-c:v", "copy"}
		if as != nil && as.CodecName != "pcm_s16le" && as.CodecName != "pcm_s24le" && as.CodecName != "pcm_s32le" && as.CodecName != "pcm_f32le" {
			args = append(args, "-c:a", "copy")
		} else if as != nil {
			args = append(args, "-c:a", "aac", "-b:a", "192k", "-ac", "2")
		}
		args = append(args, "-movflags", "+faststart", "-f", "mp4", outPath)
		return args, false
	}

	_, encArgs, hwDecode := m.videoEncoderPlan(forceSoftware)
	args := []string{"-y"}
	if hwDecode {
		args = append(args, "-hwaccel", "d3d11va")
	}
	args = append(args, "-i", it.Path, "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn")
	args = append(args, encArgs...)
	if vs != nil && (vs.Width > 1920 || vs.Height > 1080) {
		args = append(args, "-vf", "scale='min(1920,iw)':'min(1080,ih)':force_original_aspect_ratio=decrease,scale=trunc(iw/2)*2:trunc(ih/2)*2")
	}
	if as != nil {
		args = append(args, "-c:a", "aac", "-b:a", "192k", "-ac", "2")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-movflags", "+faststart", "-f", "mp4", outPath)
	return args, hwDecode || len(encArgs) > 0 && encArgs[1] != "libx264"
}

// cleanupCache enforces the configured cache size limit.
func (m *Manager) cleanupCache() {
	m.mu.Lock()
	limitMB := m.cacheLimitMB
	m.mu.Unlock()
	type f struct {
		path string
		size int64
		at   time.Time
	}
	var files []f
	var total int64
	for _, e := range mustReadDir(m.paths.CacheDir) {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, f{filepath.Join(m.paths.CacheDir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	limit := int64(limitMB) * 1024 * 1024
	if limit <= 0 {
		limit = 4096 * 1024 * 1024
	}
	if total <= limit {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, file := range files {
		if total <= limit {
			break
		}
		if err := os.Remove(file.path); err == nil {
			total -= file.size
		}
	}
}

func mustReadDir(dir string) []os.DirEntry {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	return ents
}

// PrepareStatus returns the current preparation state for an item.
func (m *Manager) PrepareStatus(it *library.Item) (state string, pct float64, msg string) {
	key := m.CacheKey(it)
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[key]; ok {
		return j.state, j.pct, j.err
	}
	return "unknown", 0, ""
}

// CachedStream resolves a cached file for serving.
func (m *Manager) CachedStream(it *library.Item) (string, bool) {
	p, _, ok := m.cachedPath(it)
	return p, ok
}

// OriginalStream returns the source path.
func (m *Manager) OriginalStream(it *library.Item) (string, bool) {
	if _, err := os.Stat(it.Path); err != nil {
		return "", false
	}
	return it.Path, true
}

// subtitleTracks lists embedded and sidecar subtitle sources.
func (m *Manager) subtitleTracks(it *library.Item, probe *ffmpeg.ProbeResult) []SubtitleTrack {
	out := []SubtitleTrack{}
	seenLang := map[string]bool{}
	for _, ss := range probe.SubtitleStreams() {
		lang, title := "", ""
		if ss.Tags != nil {
			for k, v := range ss.Tags {
				switch strings.ToLower(k) {
				case "language":
					lang = v
				case "title":
					title = v
				}
			}
		}
		label := title
		if label == "" {
			label = languageName(lang)
		}
		if label == "" {
			label = fmt.Sprintf("Track %d", ss.Index)
		}
		out = append(out, SubtitleTrack{
			ID:    fmt.Sprintf("e:%d", ss.Index),
			Label: label,
			Lang:  lang,
			Kind:  "embedded",
		})
		seenLang[strings.ToLower(lang)] = true
	}
	_ = seenLang
	for _, p := range findSidecarSubs(it.Path) {
		label := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		out = append(out, SubtitleTrack{
			ID:    "x:" + p,
			Label: label,
			Kind:  "external",
			Lang:  guessLangFromName(p),
		})
	}
	return out
}

var subExts = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true, ".sbv": true}

func findSidecarSubs(mediaPath string) []string {
	dir := filepath.Dir(mediaPath)
	stem := strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))
	stemLower := strings.ToLower(stem)
	var out []string
	dirs := []string{dir}
	for _, sub := range []string{"Subs", "subs", "Subtitles", "subtitles", "Subtitle"} {
		p := filepath.Join(dir, sub)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			dirs = append(dirs, p)
		}
	}
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			ext := strings.ToLower(filepath.Ext(name))
			if !subExts[ext] {
				continue
			}
			base := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
			if base == stemLower || strings.HasPrefix(base, stemLower+".") || strings.HasPrefix(base, stemLower+"_") || strings.HasPrefix(base, stemLower+"-") {
				out = append(out, filepath.Join(d, name))
			}
		}
	}
	sort.Strings(out)
	return out
}

var langNames = map[string]string{
	"zh": "中文", "chi": "中文", "zho": "中文", "zh-cn": "简体中文", "zh-tw": "繁體中文", "zh-hans": "简体中文", "zh-hant": "繁體中文",
	"en": "English", "eng": "English", "ja": "日本語", "jpn": "日本語", "ko": "한국어", "kor": "한국어",
	"de": "Deutsch", "ger": "Deutsch", "deu": "Deutsch", "fr": "Français", "fre": "Français", "fra": "Français",
	"it": "Italiano", "ita": "Italiano", "es": "Español", "spa": "Español", "ru": "Русский", "rus": "Русский",
}

func languageName(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "" || c == "und" {
		return ""
	}
	if n, ok := langNames[c]; ok {
		return n
	}
	if i := strings.IndexAny(c, "-_"); i > 0 {
		if n, ok := langNames[c[:i]]; ok {
			return n
		}
	}
	return strings.ToUpper(c)
}

func guessLangFromName(p string) string {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
	parts := strings.FieldsFunc(base, func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == ' ' })
	for _, part := range parts {
		if n, ok := langNames[part]; ok {
			_ = n
			return part
		}
	}
	return ""
}

// LanguageLabel exposes the human readable language name for the UI.
func LanguageLabel(code string) string { return languageName(code) }
