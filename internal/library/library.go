package library

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// SubtitleInfo is a lightweight description of an embedded subtitle track.
type SubtitleInfo struct {
	Index  int    `json:"index"`
	Codec  string `json:"codec"`
	Lang   string `json:"lang"`
	Title  string `json:"title"`
	Forced bool   `json:"forced"`
}

// Item is one library entry (a single audio or video file).
type Item struct {
	ID          string         `json:"id"`
	Path        string         `json:"path"`
	Kind        string         `json:"kind"` // audio | video
	Title       string         `json:"title"`
	Artist      string         `json:"artist"`
	Album       string         `json:"album"`
	AlbumArtist string         `json:"albumArtist"`
	Genre       string         `json:"genre"`
	Composer    string         `json:"composer,omitempty"`
	Year        int            `json:"year"`
	Track       int            `json:"track"`
	Disc        int            `json:"disc"`
	Duration    float64        `json:"duration"`
	Size        int64          `json:"size"`
	ModTime     int64          `json:"mtime"`
	Bitrate     int64          `json:"bitrate"`
	SampleRate  int            `json:"sampleRate"`
	Channels    int            `json:"channels"`
	Width       int            `json:"width"`
	Height      int            `json:"height"`
	VideoCodec  string         `json:"videoCodec"`
	AudioCodec  string         `json:"audioCodec"`
	Container   string         `json:"container"`
	HasArt      bool           `json:"hasArt"`
	ArtVersion  int64          `json:"artVersion"`
	AddedAt     int64          `json:"addedAt"`
	PlayCount   int            `json:"playCount"`
	LastPlayed  int64          `json:"lastPlayed"`
	Subtitles   []SubtitleInfo `json:"subtitles,omitempty"`
	Missing     bool           `json:"missing,omitempty"`
	Photo       *PhotoMeta     `json:"photo,omitempty"`
}

// PhotoMeta holds EXIF information and user edits for image items. Edits are
// non-destructive: they live in the library index, never in the original file.
type PhotoMeta struct {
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
	Rating      int    `json:"rating,omitempty"`
}

// Dir returns the item's parent directory.
func (i *Item) Dir() string { return filepath.Dir(i.Path) }

// Playlist is a user-created list of item IDs.
type Playlist struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Items     []string `json:"items"`
	CreatedAt int64    `json:"createdAt"`
	UpdatedAt int64    `json:"updatedAt"`
}

// DB is the persisted library state.
type DB struct {
	Version   int         `json:"version"`
	Items     []*Item     `json:"items"`
	Playlists []*Playlist `json:"playlists"`
	Folders   []string    `json:"folders"`
	Excluded  []string    `json:"excluded,omitempty"`
	LastScan  int64       `json:"lastScan"`
}

// Library owns the media index and persists it to disk.
type Library struct {
	mu         sync.RWMutex
	path       string
	db         DB
	dirty      bool
	saveMu     sync.Mutex
	scanMu     sync.Mutex
	scanning   bool
	scanCancel func()
	artDir     string
}

// New loads (or creates) the library database at path.
func New(path, artDir string) (*Library, error) {
	l := &Library{path: path, artDir: artDir}
	l.db = DB{Version: 1, Items: []*Item{}, Playlists: []*Playlist{}, Folders: []string{}}
	data, err := os.ReadFile(path)
	if err == nil && len(data) > 0 {
		var db DB
		if err := json.Unmarshal(data, &db); err != nil {
			_ = os.Rename(path, path+".corrupt")
		} else {
			if db.Items == nil {
				db.Items = []*Item{}
			}
			if db.Playlists == nil {
				db.Playlists = []*Playlist{}
			}
			if db.Folders == nil {
				db.Folders = []string{}
			}
			l.db = db
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return l, nil
}

// Save writes the database to disk atomically.
func (l *Library) Save() error {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.mu.RLock()
	data, err := json.Marshal(&l.db)
	l.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, l.path); err != nil {
		// Windows can briefly lock the destination; retry once.
		time.Sleep(80 * time.Millisecond)
		if err2 := os.Rename(tmp, l.path); err2 != nil {
			return err
		}
	}
	return nil
}

// Snapshot returns the items, playlists and folders (items are shared, read only).
func (l *Library) Snapshot() ([]*Item, []*Playlist, []string, int64) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	items := make([]*Item, len(l.db.Items))
	copy(items, l.db.Items)
	pls := make([]*Playlist, len(l.db.Playlists))
	for i, p := range l.db.Playlists {
		cp := *p
		cp.Items = append([]string(nil), p.Items...)
		pls[i] = &cp
	}
	folders := append([]string(nil), l.db.Folders...)
	return items, pls, folders, l.db.LastScan
}

// Item looks up one item by ID.
func (l *Library) Item(id string) *Item {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, it := range l.db.Items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// ByPath looks up one item by absolute path.
func (l *Library) ByPath(path string) *Item {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, it := range l.db.Items {
		if strings.EqualFold(it.Path, path) {
			return it
		}
	}
	return nil
}

// Counts returns the number of audio and video items.
func (l *Library) Counts() (audio, video int) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, it := range l.db.Items {
		if it.Kind == "video" {
			video++
		} else if it.Kind == "audio" {
			audio++
		}
	}
	return
}

// PhotoCount returns the number of image items.
func (l *Library) PhotoCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	n := 0
	for _, it := range l.db.Items {
		if it.Kind == "photo" {
			n++
		}
	}
	return n
}

// UpdatePhoto mutates a photo item and persists the library.
func (l *Library) UpdatePhoto(id string, fn func(it *Item) bool) bool {
	l.mu.Lock()
	var target *Item
	for _, it := range l.db.Items {
		if it.ID == id {
			target = it
			break
		}
	}
	if target == nil {
		l.mu.Unlock()
		return false
	}
	if target.Photo == nil {
		target.Photo = &PhotoMeta{}
	}
	if !fn(target) {
		l.mu.Unlock()
		return false
	}
	l.mu.Unlock()
	_ = l.Save()
	return true
}

// Folders returns the indexed root folders.
func (l *Library) Folders() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]string(nil), l.db.Folders...)
}

// AddFolder registers a root folder (no scan is started).
func (l *Library) AddFolder(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("not a directory")
	}
	l.mu.Lock()
	for _, f := range l.db.Folders {
		if strings.EqualFold(f, abs) {
			l.mu.Unlock()
			return nil
		}
	}
	l.db.Folders = append(l.db.Folders, abs)
	l.mu.Unlock()
	return l.Save()
}

// RemoveFolder unregisters a root folder and drops its items.
func (l *Library) RemoveFolder(dir string) error {
	l.mu.Lock()
	outF := l.db.Folders[:0]
	for _, f := range l.db.Folders {
		if !strings.EqualFold(f, dir) {
			outF = append(outF, f)
		}
	}
	l.db.Folders = outF
	outI := l.db.Items[:0]
	for _, it := range l.db.Items {
		if !isUnder(it.Path, dir) {
			outI = append(outI, it)
		}
	}
	l.db.Items = outI
	outE := l.db.Excluded[:0]
	for _, p := range l.db.Excluded {
		if !isUnder(p, dir) {
			outE = append(outE, p)
		}
	}
	l.db.Excluded = outE
	l.mu.Unlock()
	return l.Save()
}

// RemoveItems drops index entries without touching the files on disk. It also
// removes the ids from playlists so no dangling references remain.
func (l *Library) RemoveItems(ids []string) int {
	if len(ids) == 0 {
		return 0
	}
	drop := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			drop[id] = true
		}
	}
	l.mu.Lock()
	keep := l.db.Items[:0]
	removed := 0
	var removedPaths []string
	for _, it := range l.db.Items {
		if drop[it.ID] {
			removed++
			removedPaths = append(removedPaths, strings.ToLower(filepath.Clean(it.Path)))
			continue
		}
		keep = append(keep, it)
	}
	l.db.Items = keep
	for _, p := range l.db.Playlists {
		out := p.Items[:0]
		for _, id := range p.Items {
			if !drop[id] {
				out = append(out, id)
			}
		}
		p.Items = out
	}
	// Remember the paths so background rescans do not silently re-add them.
	excluded := make(map[string]bool, len(l.db.Excluded))
	for _, p := range l.db.Excluded {
		excluded[p] = true
	}
	for _, p := range removedPaths {
		if !excluded[p] {
			l.db.Excluded = append(l.db.Excluded, p)
			excluded[p] = true
		}
	}
	l.mu.Unlock()
	if removed > 0 {
		_ = l.Save()
	}
	return removed
}

// Excluded returns the paths hidden by the user.
func (l *Library) Excluded() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]string(nil), l.db.Excluded...)
}

// RestoreExcluded clears the hidden list so the next scan can re-index them.
func (l *Library) RestoreExcluded() int {
	l.mu.Lock()
	n := len(l.db.Excluded)
	l.db.Excluded = nil
	l.mu.Unlock()
	if n > 0 {
		_ = l.Save()
	}
	return n
}

func isUnder(path, dir string) bool {
	p := strings.ToLower(filepath.Clean(path))
	d := strings.ToLower(filepath.Clean(dir))
	return strings.HasPrefix(p, d+string(os.PathSeparator)) || p == d
}

// MakeID derives a stable identifier from a path.
func MakeID(path string) string {
	sum := sha1.Sum([]byte(strings.ToLower(filepath.Clean(path))))
	return hex.EncodeToString(sum[:])[:20]
}

// MarkPlayed increments the play counter for an item.
func (l *Library) MarkPlayed(id string, now int64) {
	l.mu.Lock()
	for _, it := range l.db.Items {
		if it.ID == id {
			it.PlayCount++
			it.LastPlayed = now
			break
		}
	}
	l.mu.Unlock()
	_ = l.Save()
}

// CreatePlaylist adds an empty playlist.
func (l *Library) CreatePlaylist(name string) (*Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Playlist"
	}
	now := time.Now().UnixMilli()
	p := &Playlist{
		ID:        fmt.Sprintf("pl%d", now),
		Name:      name,
		Items:     []string{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	l.mu.Lock()
	l.db.Playlists = append(l.db.Playlists, p)
	l.mu.Unlock()
	if err := l.Save(); err != nil {
		return nil, err
	}
	cp := *p
	cp.Items = append([]string(nil), p.Items...)
	return &cp, nil
}

// UpdatePlaylist renames and/or replaces the item list.
func (l *Library) UpdatePlaylist(id, name string, items []string) (*Playlist, error) {
	l.mu.Lock()
	var target *Playlist
	for _, p := range l.db.Playlists {
		if p.ID == id {
			target = p
			break
		}
	}
	if target == nil {
		l.mu.Unlock()
		return nil, errors.New("playlist not found")
	}
	if strings.TrimSpace(name) != "" {
		target.Name = strings.TrimSpace(name)
	}
	if items != nil {
		target.Items = append([]string(nil), items...)
	}
	target.UpdatedAt = time.Now().UnixMilli()
	cp := *target
	cp.Items = append([]string(nil), target.Items...)
	l.mu.Unlock()
	if err := l.Save(); err != nil {
		return nil, err
	}
	return &cp, nil
}

// DeletePlaylist removes a playlist.
func (l *Library) DeletePlaylist(id string) error {
	l.mu.Lock()
	out := l.db.Playlists[:0]
	for _, p := range l.db.Playlists {
		if p.ID != id {
			out = append(out, p)
		}
	}
	l.db.Playlists = out
	l.mu.Unlock()
	return l.Save()
}

// ArtPath returns the cached cover path for an item.
func (l *Library) ArtPath(id string) string {
	return filepath.Join(l.artDir, id+".jpg")
}

// SetArt records that an item now has artwork on disk.
func (l *Library) SetArt(id string, ver int64) {
	l.mu.Lock()
	for _, it := range l.db.Items {
		if it.ID == id {
			it.HasArt = true
			it.ArtVersion = ver
			break
		}
	}
	l.mu.Unlock()
}

// SortedItems returns items sorted by artist/album/track for stable UI output.
func SortedItems(items []*Item) []*Item {
	out := append([]*Item(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Artist != out[j].Artist {
			return out[i].Artist < out[j].Artist
		}
		if out[i].Album != out[j].Album {
			return out[i].Album < out[j].Album
		}
		if out[i].Disc != out[j].Disc {
			return out[i].Disc < out[j].Disc
		}
		if out[i].Track != out[j].Track {
			return out[i].Track < out[j].Track
		}
		return out[i].Title < out[j].Title
	})
	return out
}
