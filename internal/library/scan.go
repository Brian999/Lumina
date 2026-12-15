package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"prismplayer/internal/ffmpeg"
)

// Progress reports the state of a library scan to the UI.
type Progress struct {
	Running bool   `json:"running"`
	Phase   string `json:"phase"` // enumerate | probe | art | save | done | cancelled | error
	Total   int    `json:"total"`
	Done    int    `json:"done"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Removed int    `json:"removed"`
	Current string `json:"current"`
	Error   string `json:"error"`
}

// Scanner indexes media files into a Library.
type Scanner struct {
	lib *Library
	ff  *ffmpeg.FFmpeg

	mu         sync.Mutex
	running    bool
	background bool
	cancel     context.CancelFunc
	progress   Progress
	onEvent    func(Progress)
}

// NewScanner creates a scanner for lib using ffmpeg for metadata.
func NewScanner(lib *Library, ff *ffmpeg.FFmpeg) *Scanner {
	return &Scanner{lib: lib, ff: ff}
}

// OnEvent registers a progress callback (called from worker goroutines).
func (s *Scanner) OnEvent(fn func(Progress)) {
	s.mu.Lock()
	s.onEvent = fn
	s.mu.Unlock()
}

// Running reports whether a scan is in progress.
func (s *Scanner) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Status returns the latest progress snapshot.
func (s *Scanner) Status() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.progress
	p.Running = s.running
	return p
}

func (s *Scanner) emit(p Progress) {
	s.mu.Lock()
	p.Running = s.running
	s.progress = p
	cb := s.onEvent
	s.mu.Unlock()
	if cb != nil {
		cb(p)
	}
}

// Start launches a scan in the background. It returns false when one is already running.
func (s *Scanner) Start() bool {
	return s.start(false)
}

// StartBackground launches a low-priority incremental scan: one probe worker,
// yielding between files so playback and the UI keep the CPU.
func (s *Scanner) StartBackground() bool {
	return s.start(true)
}

func (s *Scanner) start(background bool) bool {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.running = true
	s.background = background
	s.cancel = cancel
	s.progress = Progress{Running: true, Phase: "enumerate"}
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.running = false
			cancel()
			s.mu.Unlock()
		}()
		err := s.scan(ctx)
		p := s.Status()
		if err != nil {
			if errors.Is(err, context.Canceled) {
				p.Phase = "cancelled"
			} else {
				p.Phase = "error"
				p.Error = err.Error()
			}
		} else {
			p.Phase = "done"
		}
		s.emit(p)
	}()
	return true
}

// Cancel stops a running scan.
func (s *Scanner) Cancel() {
	s.mu.Lock()
	c := s.cancel
	s.mu.Unlock()
	if c != nil {
		c()
	}
}

type candidate struct {
	path  string
	kind  string
	size  int64
	mtime int64
}

func (s *Scanner) scan(ctx context.Context) error {
	if s.background {
		ctx = ffmpeg.WithLowPriority(ctx)
	}
	if !s.ff.Available() {
		return errors.New("ffmpeg/ffprobe not found; install ffmpeg or set its location in Settings → Advanced")
	}
	folders := s.lib.Folders()
	s.emit(Progress{Running: true, Phase: "enumerate"})
	if len(folders) == 0 {
		return nil
	}

	// 1. Enumerate candidate files.
	var cands []candidate
	seen := map[string]bool{}
	excluded := map[string]bool{}
	for _, p := range s.lib.Excluded() {
		excluded[strings.ToLower(filepath.Clean(p))] = true
	}
	for _, root := range folders {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		root = filepath.Clean(root)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // inaccessible entries are skipped, not fatal
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				name := strings.ToLower(d.Name())
				if path != root && (strings.HasPrefix(name, ".") || name == "$recycle.bin" || name == "system volume information" || name == "node_modules") {
					return filepath.SkipDir
				}
				if strings.HasSuffix(path, ":") { // pseudo dirs
					return filepath.SkipDir
				}
				return nil
			}
			kind := ffmpeg.KindOf(d.Name())
			if kind == "" {
				return nil
			}
			if excluded[strings.ToLower(filepath.Clean(path))] {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			key := strings.ToLower(path)
			if seen[key] {
				return nil
			}
			seen[key] = true
			cands = append(cands, candidate{path: path, kind: kind, size: info.Size(), mtime: info.ModTime().UnixMilli()})
			return nil
		})
		if err != nil && !errors.Is(err, filepath.SkipDir) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}

	p := Progress{Running: true, Phase: "probe", Total: len(cands)}
	s.emit(p)

	// Snapshot existing items by ID.
	items, playlists, _, _ := s.lib.Snapshot()
	existing := make(map[string]*Item, len(items))
	for _, it := range items {
		existing[it.ID] = it
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		newItems = make([]*Item, 0, len(cands))
		work     = make(chan candidate)
		artCh    = make(chan *Item, 256)
		done     int
		added    int
		updated  int
	)

	artWorkers := 2
	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}
	if s.background {
		artWorkers = 1
		workers = 1
	}

	artWG := sync.WaitGroup{}
	for i := 0; i < artWorkers; i++ {
		artWG.Add(1)
		go func() {
			defer artWG.Done()
			if s.background {
				enterLowPriority()
				defer leaveLowPriority()
			}
			for it := range artCh {
				s.ensureArt(ctx, it)
				if s.background {
					time.Sleep(40 * time.Millisecond)
				}
			}
		}()
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.background {
				enterLowPriority()
				defer leaveLowPriority()
			}
			for c := range work {
				if ctx.Err() != nil {
					continue
				}
				id := MakeID(c.path)
				old := existing[id]
				it := old
				unchanged := old != nil && old.Size == c.size && old.ModTime == c.mtime
				if unchanged && c.kind == "photo" && old.Photo == nil {
					unchanged = false
				}
				if unchanged {
					it.Missing = false
					mu.Lock()
					newItems = append(newItems, it)
					done++
					curDone := done
					mu.Unlock()
					s.emit(Progress{Running: true, Phase: "probe", Total: len(cands), Done: curDone, Added: added, Updated: updated, Current: c.path})
					continue
				}
				if c.kind == "photo" {
					ni := photoItem(id, old, c.path, c.size, c.mtime)
					mu.Lock()
					newItems = append(newItems, ni)
					done++
					curDone := done
					if old == nil {
						added++
					} else {
						updated++
					}
					a, u := added, updated
					mu.Unlock()
					s.emit(Progress{Running: true, Phase: "probe", Total: len(cands), Done: curDone, Added: a, Updated: u, Current: c.path})
					if s.background {
						time.Sleep(8 * time.Millisecond)
					}
					continue
				}
				probed, err := s.ff.Probe(ctx, c.path, 25*time.Second)
				if err != nil {
					// Keep a placeholder so the file is still listed and playable.
					probed = nil
				}
				if s.background && probed != nil {
					time.Sleep(25 * time.Millisecond)
				}
				ni := &Item{
					ID:      id,
					Path:    c.path,
					Kind:    c.kind,
					Size:    c.size,
					ModTime: c.mtime,
					AddedAt: time.Now().UnixMilli(),
				}
				if old != nil {
					ni.AddedAt = old.AddedAt
					ni.PlayCount = old.PlayCount
					ni.LastPlayed = old.LastPlayed
					ni.HasArt = old.HasArt
					ni.ArtVersion = old.ArtVersion
					ni.Missing = false
				}
				if probed != nil {
					applyProbe(ni, probed)
				} else {
					ni.Title = cleanTitle(filepath.Base(c.path))
					ni.Artist = "Unknown Artist"
				}
				mu.Lock()
				newItems = append(newItems, ni)
				done++
				curDone := done
				if old == nil {
					added++
				} else {
					updated++
				}
				a, u := added, updated
				mu.Unlock()
				s.emit(Progress{Running: true, Phase: "probe", Total: len(cands), Done: curDone, Added: a, Updated: u, Current: c.path})
				if probed != nil {
					needArt := !ni.HasArt || old == nil || old.ModTime != ni.ModTime
					if needArt {
						select {
						case artCh <- ni:
						default:
						}
					}
				}
			}
		}()
	}

	go func() {
	loop:
		for _, c := range cands {
			select {
			case work <- c:
			case <-ctx.Done():
				break loop
			}
		}
		close(work)
	}()

	wg.Wait()
	close(artCh)
	artWG.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	// 3. Write results, dropping items that disappeared.
	removed := 0
	mu.Lock()
	final := make([]*Item, 0, len(newItems))
	liveIDs := map[string]bool{}
	for _, it := range newItems {
		liveIDs[it.ID] = true
		final = append(final, it)
	}
	for _, it := range items {
		if !liveIDs[it.ID] {
			removed++
		}
	}
	mu.Unlock()

	s.emit(Progress{Running: true, Phase: "save", Total: len(cands), Done: done, Added: added, Updated: updated, Removed: removed})
	if err := s.lib.replaceItems(SortedItems(final)); err != nil {
		return err
	}
	_ = playlists
	s.emit(Progress{Running: true, Phase: "done", Total: len(cands), Done: done, Added: added, Updated: updated, Removed: removed})
	return nil
}

func (s *Scanner) ensureArt(ctx context.Context, it *Item) {
	if it.HasArt {
		return
	}
	out := s.lib.ArtPath(it.ID)
	if fileExists(out) {
		it.HasArt = true
		it.ArtVersion = it.ModTime
		return
	}
	var ok bool
	if it.Kind == "video" {
		ok = s.ff.ExtractVideoThumb(ctx, it.Path, it.Duration, out)
	} else {
		ok = s.ff.ExtractEmbeddedCover(ctx, it.Path, out)
		if !ok {
			ok = s.ff.ExtractFolderCover(filepath.Dir(it.Path), out)
		}
	}
	if ok {
		it.HasArt = true
		it.ArtVersion = it.ModTime
	}
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// replaceItems swaps the item list and persists.
func (l *Library) replaceItems(items []*Item) error {
	l.mu.Lock()
	l.db.Items = items
	l.db.LastScan = time.Now().UnixMilli()
	l.mu.Unlock()
	return l.Save()
}

func applyProbe(it *Item, p *ffmpeg.ProbeResult) {
	tags := map[string]string{}
	for k, v := range p.Format.Tags {
		tags[strings.ToLower(k)] = v
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := tags[k]; ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}

	base := cleanTitle(filepath.Base(it.Path))
	it.Title = get("title")
	if it.Title == "" {
		it.Title = base
	}
	it.Artist = get("artist", "album_artist", "albumartist", "performer", "author")
	if it.Artist == "" {
		it.Artist = "Unknown Artist"
	}
	it.Album = get("album")
	it.AlbumArtist = get("album_artist", "albumartist")
	if it.AlbumArtist == "" {
		it.AlbumArtist = it.Artist
	}
	it.Genre = get("genre")
	it.Composer = get("composer")
	it.Year = parseYear(get("date", "year", "originaldate", "creation_time"))
	it.Track = parseIndex(get("track", "tracknumber"))
	it.Disc = parseIndex(get("disc", "discnumber"))
	it.Duration = p.Duration()
	it.Container = p.Format.FormatName
	it.Bitrate = parseInt64(p.Format.BitRate)

	if vs := p.FirstOfType("video"); vs != nil {
		it.Width, it.Height = vs.Width, vs.Height
		if vs.Disposition != nil && vs.Disposition["attached_pic"] == 1 {
			// Embedded cover art, not a real video track.
		} else {
			it.VideoCodec = vs.CodecName
		}
	}
	if as := p.FirstOfType("audio"); as != nil {
		it.AudioCodec = as.CodecName
		it.SampleRate = int(parseInt64(as.SampleRate))
		it.Channels = as.Channels
		if it.Bitrate == 0 {
			it.Bitrate = parseInt64(as.BitRate)
		}
	}
	if it.Kind == "video" && it.VideoCodec == "" {
		// A file with a video extension but no video stream: treat as audio.
		if p.FirstOfType("audio") != nil && it.Width == 0 {
			it.Kind = "audio"
		}
	}
	for _, ss := range p.SubtitleStreams() {
		lang := ""
		title := ""
		forced := false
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
		if ss.Disposition != nil && ss.Disposition["forced"] == 1 {
			forced = true
		}
		it.Subtitles = append(it.Subtitles, SubtitleInfo{Index: ss.Index, Codec: ss.CodecName, Lang: lang, Title: title, Forced: forced})
	}
}

func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) >= 4 {
		if y, err := strconv.Atoi(s[:4]); err == nil && y > 1800 && y < 3000 {
			return y
		}
	}
	return 0
}

func parseIndex(s string) int {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "/"); i > 0 {
		s = s[:i]
	}
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func parseInt64(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	// Some tags look like "320000" while others use "320 kb/s".
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func cleanTitle(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	// "01 - Song", "01. Song", "01_Song"
	i := 0
	for i < len(base) && base[i] >= '0' && base[i] <= '9' {
		i++
	}
	if i > 0 && i < len(base) {
		rest := base[i:]
		trimmed := strings.TrimLeft(rest, " .-_")
		if len(trimmed) > 0 && len(rest)-len(trimmed) > 0 {
			base = trimmed
		}
	}
	return strings.TrimSpace(base)
}
