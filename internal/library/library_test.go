package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveItemsKeepsFilesAndCleansPlaylists(t *testing.T) {
	dir := t.TempDir()
	media := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(media, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := DB{
		Version: 1,
		Items: []*Item{
			{ID: "a", Path: media, Kind: "audio", Title: "Song"},
			{ID: "b", Path: filepath.Join(dir, "other.mp3"), Kind: "audio", Title: "Other"},
		},
		Playlists: []*Playlist{{ID: "p", Name: "Mix", Items: []string{"a", "b"}}},
		Folders:   []string{dir},
	}
	raw, _ := json.Marshal(db)
	path := filepath.Join(dir, "library.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := New(path, filepath.Join(dir, "art"))
	if err != nil {
		t.Fatal(err)
	}
	removed := lib.RemoveItems([]string{"a"})
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	items, playlists, _, _ := lib.Snapshot()
	if len(items) != 1 || items[0].ID != "b" {
		t.Fatalf("items = %+v", items)
	}
	if len(playlists) != 1 || len(playlists[0].Items) != 1 || playlists[0].Items[0] != "b" {
		t.Fatalf("playlist = %+v", playlists)
	}
	excluded := lib.Excluded()
	if len(excluded) != 1 || excluded[0] != strings.ToLower(media) {
		t.Fatalf("excluded = %+v", excluded)
	}
	if _, err := os.Stat(media); err != nil {
		t.Fatalf("file should be untouched: %v", err)
	}
	if n := lib.RestoreExcluded(); n != 1 {
		t.Fatalf("restore = %d, want 1", n)
	}
	if len(lib.Excluded()) != 0 {
		t.Fatal("excluded list should be empty")
	}
}
