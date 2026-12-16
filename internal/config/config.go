package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	AppName       = "Lumina"
	legacyAppName = "PrismPlayer"
	AppTitle      = "Lumina"
	AppVersion    = "1.2.1" // MAJOR.MINOR.BUILD; see AGENTS.md version rules
)

// AppBuildDate is the build date shown in About; build.ps1 injects the
// current date via -ldflags "-X prismplayer/internal/config.AppBuildDate=...".
var AppBuildDate = "2026-12-16"

// AppVersionShort returns MAJOR.MINOR (the build field is hidden in titles).
func AppVersionShort() string {
	parts := strings.Split(AppVersion, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return AppVersion
}

// legacyDataNames lists previous product names whose data directories are
// migrated to the current one on first launch.
var legacyDataNames = []string{"mPlayer", "PrismPlayer"}

// EQBandCount is the number of graphic equalizer bands.
const EQBandCount = 10

// EQFrequencies are the center frequencies of the 10 bands (Hz).
var EQFrequencies = [EQBandCount]float64{31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}

// EQPreset is a user-saved equalizer configuration. It accepts the legacy
// bare band array form when loading older settings files.
type EQPreset struct {
	Bands   []float64 `json:"bands"`
	Preamp  float64   `json:"preamp"`
	Balance float64   `json:"balance"`
	Mono    bool      `json:"mono"`
	Limiter bool      `json:"limiter"`
}

// UnmarshalJSON accepts both {"bands":..., ...} and the old [..] band array.
func (p *EQPreset) UnmarshalJSON(data []byte) error {
	var arr []float64
	if err := json.Unmarshal(data, &arr); err == nil {
		p.Bands = arr
		p.Limiter = true
		return nil
	}
	type raw EQPreset
	var r raw
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	*p = EQPreset(r)
	return nil
}

// CleanEQPresets normalises and bounds user-saved presets.
func CleanEQPresets(in map[string]EQPreset) map[string]EQPreset {
	out := map[string]EQPreset{}
	if len(in) == 0 {
		return out
	}
	count := 0
	for name, p := range in {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if r := []rune(name); len(r) > 60 {
			name = string(r[:60])
		}
		if _, exists := out[name]; !exists && count >= 40 {
			continue
		}
		bands := make([]float64, EQBandCount)
		copy(bands, p.Bands)
		for i, v := range bands {
			if v < -12 {
				v = -12
			}
			if v > 12 {
				v = 12
			}
			bands[i] = v
		}
		pre := p.Preamp
		if pre < -12 {
			pre = -12
		}
		if pre > 12 {
			pre = 12
		}
		bal := p.Balance
		if bal < -1 {
			bal = -1
		}
		if bal > 1 {
			bal = 1
		}
		out[name] = EQPreset{Bands: bands, Preamp: pre, Balance: bal, Mono: p.Mono, Limiter: p.Limiter}
		count++
	}
	return out
}

// EQSettings holds the graphic equalizer state.
type EQSettings struct {
	Enabled   bool                `json:"enabled"`
	Preset    string              `json:"preset"`
	Preamp    float64             `json:"preamp"`    // dB, -12..12
	Bands     []float64           `json:"bands"`     // dB, -12..12, len == EQBandCount
	Balance   float64             `json:"balance"`   // -1 (left) .. 1 (right)
	Mono      bool                `json:"mono"`      // downmix to mono
	Limiter   bool                `json:"limiter"`   // soft limiter to avoid clipping
	Normalize bool                `json:"normalize"` // loudness normalisation (approx)
	Custom    map[string]EQPreset `json:"custom"`    // user saved presets
}

// SubtitleSettings holds subtitle presentation preferences.
type SubtitleSettings struct {
	Enabled    bool    `json:"enabled"`
	DelayMs    int     `json:"delayMs"`
	FontSize   int     `json:"fontSize"`   // px
	Color      string  `json:"color"`      // hex
	Background string  `json:"background"` // rgba() string
	Position   float64 `json:"position"`   // 0..100 (% from bottom anchor group)
	Bold       bool    `json:"bold"`
}

// Settings is the persisted user configuration.
type Settings struct {
	Language        string           `json:"language"` // "" => follow system
	Theme           string           `json:"theme"`    // system | dark | light
	Volume          float64          `json:"volume"`   // 0..1
	Muted           bool             `json:"muted"`
	Repeat          string           `json:"repeat"` // off | all | one
	Shuffle         bool             `json:"shuffle"`
	Speed           float64          `json:"speed"`
	PlaybackMode    string           `json:"playbackMode"` // audio|video (persisted)
	AutoPlayNext    bool             `json:"autoPlayNext"`
	Visualizer      bool             `json:"visualizer"`
	VisualizerStyle string           `json:"visualizerStyle"` // bars | mirror | wave
	LastView        string           `json:"lastView"`
	LastItemID      string           `json:"lastItemId"`
	EQ              EQSettings       `json:"eq"`
	SoundEffect     string           `json:"soundEffect"` // tone/space preset id
	Subtitles       SubtitleSettings `json:"subtitles"`
	FfmpegPath      string           `json:"ffmpegPath"`
	CacheLimitMB    int              `json:"cacheLimitMb"`
	ResumePlayback  bool             `json:"resumePlayback"`
	Crossfade       float64          `json:"crossfade"`
	WindowState     WindowState      `json:"windowState"`
	VideoFit        string           `json:"videoFit"` // contain | cover
	Decoder         string           `json:"decoder"`  // auto | software | nvenc | qsv | amf | d3d11va
	MinimizeToTray  bool             `json:"minimizeToTray"`
	OverlayControls bool             `json:"overlayControls"`
	OverlayOpacity  int              `json:"overlayOpacity"`      // percent, 20..100
	BackgroundScan  bool             `json:"backgroundScan"`      // low priority auto import
	ScanIntervalMin int              `json:"scanIntervalMinutes"` // minutes between background scans
	PhotoEffect     string           `json:"photoEffect"`         // auto | transition id
	PhotoSlideInt   int              `json:"photoSlideInterval"`  // milliseconds per slide
	PhotoBgmMode    string           `json:"photoBgmMode"`        // off | single | list
	PhotoBgmTrack   string           `json:"photoBgmTrack"`       // single-track id
	PhotoBgmTracks  []string         `json:"photoBgmTracks"`      // playlist selection (empty = all)
	PhotoBgmVolume  int              `json:"photoBgmVolume"`      // percent, 0..100
	UIStyle         string           `json:"uiStyle"`             // macos | ubuntu | win11 | vista | win32
	RecentlyPlayed  []RecentlyItem   `json:"recentlyPlayed"`
}

// RecentlyItem is a lightweight record used for the "recently played" shelf.
type RecentlyItem struct {
	ID       string  `json:"id"`
	PlayedAt int64   `json:"playedAt"`
	Position float64 `json:"position"`
}

// WindowState persists the last window geometry.
type WindowState struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
}

func DefaultSettings() Settings {
	bands := make([]float64, EQBandCount)
	return Settings{
		Language:        "",
		Theme:           "dark",
		Volume:          0.8,
		Repeat:          "off",
		Speed:           1,
		AutoPlayNext:    true,
		Visualizer:      true,
		VisualizerStyle: "classic",
		LastView:        "home",
		EQ: EQSettings{
			Enabled: false,
			Preset:  "flat",
			Preamp:  0,
			Bands:   bands,
			Balance: 0,
			Limiter: true,
		},
		SoundEffect: "off",
		Subtitles: SubtitleSettings{
			Enabled:    true,
			DelayMs:    0,
			FontSize:   26,
			Color:      "#ffffff",
			Background: "rgba(0,0,0,0.55)",
			Position:   8,
			Bold:       true,
		},
		CacheLimitMB:    4096,
		ResumePlayback:  true,
		VideoFit:        "contain",
		Decoder:         "auto",
		MinimizeToTray:  true,
		OverlayControls: true,
		OverlayOpacity:  85,
		BackgroundScan:  true,
		ScanIntervalMin: 15,
		PhotoEffect:     "auto",
		PhotoSlideInt:   4000,
		PhotoBgmMode:    "list",
		PhotoBgmTrack:   "serene",
		PhotoBgmTracks:  []string{},
		PhotoBgmVolume:  55,
		UIStyle:         "win11",
	}
}

// Paths bundles all filesystem locations used by the application.
type Paths struct {
	ConfigDir string
	DataDir   string
	CacheDir  string
	ArtDir    string
	LogDir    string
	BinDir    string
	ToolsDir  string
	PhotoDir  string
}

// ResolvePaths computes the on-disk locations, creating them as needed.
func ResolvePaths() (Paths, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, err
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, err
	}
	exe, _ := os.Executable()
	exeDir := filepath.Dir(exe)

	for _, legacy := range legacyDataNames {
		migrateLegacy(filepath.Join(cfgDir, legacy), filepath.Join(cfgDir, AppName))
		migrateLegacy(filepath.Join(cacheDir, legacy), filepath.Join(cacheDir, AppName))
	}

	p := Paths{
		ConfigDir: filepath.Join(cfgDir, AppName),
		DataDir:   filepath.Join(cfgDir, AppName),
		CacheDir:  filepath.Join(cacheDir, AppName, "cache"),
		ArtDir:    filepath.Join(cacheDir, AppName, "art"),
		LogDir:    filepath.Join(cacheDir, AppName, "logs"),
		BinDir:    filepath.Join(exeDir, "bin"),
		ToolsDir:  filepath.Join(cacheDir, AppName, "tools"),
		PhotoDir:  filepath.Join(cacheDir, AppName, "photos"),
	}
	for _, d := range []string{p.ConfigDir, p.CacheDir, p.ArtDir, p.LogDir, p.ToolsDir, p.PhotoDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return p, err
		}
	}
	return p, nil
}

// migrateLegacy moves data from the pre-rename directory once. Failures are
// ignored: the new directory is created anyway and the app starts fresh.
func migrateLegacy(old, next string) {
	if old == next {
		return
	}
	if _, err := os.Stat(next); err == nil {
		return
	}
	if _, err := os.Stat(old); err != nil {
		return
	}
	_ = os.Rename(old, next)
}

// cleanTrackIDs deduplicates and bounds the selected BGM track list.
func cleanTrackIDs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, id := range in {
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
	return out
}

// Store is a concurrency-safe settings store backed by a JSON file.
type Store struct {
	mu       sync.RWMutex
	path     string
	settings Settings
	onChange func(Settings)
}

// OpenStore loads settings from disk, creating defaults when missing.
func OpenStore(dir string) (*Store, error) {
	s := &Store{
		path:     filepath.Join(dir, "settings.json"),
		settings: DefaultSettings(),
	}
	data, err := os.ReadFile(s.path)
	if err == nil && len(data) > 0 {
		// Decode on top of defaults so new fields keep sensible values.
		if err := json.Unmarshal(data, &s.settings); err != nil {
			// Corrupt settings should never block startup: back it up.
			_ = os.Rename(s.path, s.path+".corrupt")
			s.settings = DefaultSettings()
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	s.normalise()
	return s, nil
}

func (s *Store) normalise() {
	d := DefaultSettings()
	if s.settings.Theme == "" {
		s.settings.Theme = d.Theme
	}
	if s.settings.Volume <= 0 || s.settings.Volume > 1 {
		if s.settings.Volume != 0 {
			s.settings.Volume = d.Volume
		}
	}
	if s.settings.Speed <= 0 {
		s.settings.Speed = 1
	}
	if s.settings.Repeat == "" {
		s.settings.Repeat = "off"
	}
	if len(s.settings.EQ.Bands) != EQBandCount {
		bands := make([]float64, EQBandCount)
		copy(bands, s.settings.EQ.Bands)
		s.settings.EQ.Bands = bands
	}
	if s.settings.EQ.Preset == "" {
		s.settings.EQ.Preset = "flat"
	}
	if s.settings.Subtitles.FontSize < 10 {
		s.settings.Subtitles.FontSize = d.Subtitles.FontSize
	}
	if s.settings.VideoFit == "" {
		s.settings.VideoFit = "contain"
	}
	if s.settings.Decoder == "" {
		s.settings.Decoder = "auto"
	}
	if s.settings.SoundEffect == "" || len(s.settings.SoundEffect) > 32 {
		s.settings.SoundEffect = d.SoundEffect
	}
	if s.settings.CacheLimitMB <= 0 {
		s.settings.CacheLimitMB = d.CacheLimitMB
	}
	if s.settings.OverlayOpacity < 20 || s.settings.OverlayOpacity > 100 {
		s.settings.OverlayOpacity = d.OverlayOpacity
	}
	if s.settings.ScanIntervalMin < 5 || s.settings.ScanIntervalMin > 360 {
		s.settings.ScanIntervalMin = d.ScanIntervalMin
	}
	if s.settings.PhotoEffect == "" || len(s.settings.PhotoEffect) > 24 {
		s.settings.PhotoEffect = "auto"
	}
	if s.settings.PhotoSlideInt < 1000 || s.settings.PhotoSlideInt > 60000 {
		s.settings.PhotoSlideInt = 4000
	}
	switch s.settings.PhotoBgmMode {
	case "off", "single", "list":
	default:
		// Older settings files predate the BGM fields; start with music on.
		s.settings.PhotoBgmMode = "list"
		if s.settings.PhotoBgmVolume == 0 {
			s.settings.PhotoBgmVolume = d.PhotoBgmVolume
		}
	}
	if s.settings.PhotoBgmVolume < 0 || s.settings.PhotoBgmVolume > 100 {
		s.settings.PhotoBgmVolume = d.PhotoBgmVolume
	}
	if s.settings.PhotoBgmTrack == "" || len(s.settings.PhotoBgmTrack) > 32 {
		s.settings.PhotoBgmTrack = "serene"
	}
	s.settings.PhotoBgmTracks = cleanTrackIDs(s.settings.PhotoBgmTracks)
	switch s.settings.UIStyle {
	case "macos", "ubuntu", "win11", "vista", "win32":
	default:
		s.settings.UIStyle = "win11"
	}
	if s.settings.RecentlyPlayed == nil {
		s.settings.RecentlyPlayed = []RecentlyItem{}
	}
	s.settings.EQ.Custom = CleanEQPresets(s.settings.EQ.Custom)
	if s.settings.EQ.Balance < -1 || s.settings.EQ.Balance > 1 {
		s.settings.EQ.Balance = 0
	}
}

// Get returns a copy of the current settings.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.settings
	cp.EQ.Bands = append([]float64{}, s.settings.EQ.Bands...)
	cp.EQ.Custom = CleanEQPresets(s.settings.EQ.Custom)
	cp.RecentlyPlayed = append([]RecentlyItem{}, s.settings.RecentlyPlayed...)
	return cp
}

// Set replaces the settings, normalises them and persists them.
func (s *Store) Set(next Settings) error {
	s.mu.Lock()
	s.settings = next
	s.mu.Unlock()
	s.normalise()
	if err := s.save(); err != nil {
		return err
	}
	if cb := s.onChange; cb != nil {
		cb(s.Get())
	}
	return nil
}

// Update applies a mutation then persists.
func (s *Store) Update(fn func(*Settings)) error {
	s.mu.Lock()
	fn(&s.settings)
	cp := s.settings
	s.mu.Unlock()
	_ = cp
	s.normalise()
	if err := s.save(); err != nil {
		return err
	}
	if cb := s.onChange; cb != nil {
		cb(s.Get())
	}
	return nil
}

// OnChange registers a callback triggered after each successful save.
func (s *Store) OnChange(fn func(Settings)) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) save() error {
	s.mu.RLock()
	data, err := json.MarshalIndent(s.settings, "", "  ")
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		time.Sleep(80 * time.Millisecond)
		if err2 := os.Rename(tmp, s.path); err2 != nil {
			return err2
		}
	}
	return nil
}

// AddRecent records a playback for the "recently played" shelf.
func (s *Store) AddRecent(id string, position float64, now int64) {
	_ = s.Update(func(st *Settings) {
		out := st.RecentlyPlayed[:0]
		for _, r := range st.RecentlyPlayed {
			if r.ID != id {
				out = append(out, r)
			}
		}
		st.RecentlyPlayed = append([]RecentlyItem{{ID: id, PlayedAt: now, Position: position}}, out...)
		if len(st.RecentlyPlayed) > 40 {
			st.RecentlyPlayed = st.RecentlyPlayed[:40]
		}
	})
}

// ClearRecent empties the recently played list.
func (s *Store) ClearRecent() {
	_ = s.Update(func(st *Settings) { st.RecentlyPlayed = []RecentlyItem{} })
}

// DataFile returns a path inside the config directory.
func (p Paths) DataFile(name string) string {
	return filepath.Join(p.DataDir, name)
}

// CacheFile returns a path inside the cache directory.
func (p Paths) CacheFile(name string) string {
	return filepath.Join(p.CacheDir, name)
}

func (s *Settings) String() string {
	return fmt.Sprintf("Lumina settings (lang=%q theme=%q volume=%.2f)", s.Language, s.Theme, s.Volume)
}
