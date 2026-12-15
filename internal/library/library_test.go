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

func TestPlaylistEmptyItemsEncodeAsArray(t *testing.T) {
	dir := t.TempDir()
	lib, err := New(filepath.Join(dir, "library.json"), filepath.Join(dir, "art"))
	if err != nil {
		t.Fatal(err)
	}
	pl, err := lib.CreatePlaylist("Mix")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(pl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("created playlist JSON = %s, want items:[]", raw)
	}
	_, pls, _, _ := lib.Snapshot()
	raw, _ = json.Marshal(pls)
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("snapshot JSON = %s, want items:[]", raw)
	}
	upd, err := lib.UpdatePlaylist(pl.ID, "", []string{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(upd)
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("updated playlist JSON = %s, want items:[]", raw)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "library.json"))
	if !strings.Contains(string(data), `"items":[]`) {
		t.Fatalf("disk JSON = %s, want items:[]", data)
	}
}

func TestPlaylistUpdateRenameKeepsItemsAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	lib, err := New(filepath.Join(dir, "library.json"), filepath.Join(dir, "art"))
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := lib.CreatePlaylist("One")
	if _, err := lib.UpdatePlaylist(pl.ID, "", []string{"a", "b", "a", ""}); err != nil {
		t.Fatal(err)
	}
	got, err := lib.UpdatePlaylist(pl.ID, "Renamed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Renamed" {
		t.Fatalf("name = %q", got.Name)
	}
	if len(got.Items) != 2 || got.Items[0] != "a" || got.Items[1] != "b" {
		t.Fatalf("items = %+v", got.Items)
	}
	if _, err := lib.UpdatePlaylist("missing", "x", nil); err != ErrPlaylistNotFound {
		t.Fatalf("update missing err = %v, want ErrPlaylistNotFound", err)
	}
	if err := lib.DeletePlaylist("missing"); err != ErrPlaylistNotFound {
		t.Fatalf("delete missing err = %v, want ErrPlaylistNotFound", err)
	}
}

func TestPlaylistIDUniqueWithinMillisecond(t *testing.T) {
	dir := t.TempDir()
	lib, err := New(filepath.Join(dir, "library.json"), filepath.Join(dir, "art"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := 0; i < 25; i++ {
		pl, err := lib.CreatePlaylist("p")
		if err != nil {
			t.Fatal(err)
		}
		if seen[pl.ID] {
			t.Fatalf("duplicate playlist ID %q", pl.ID)
		}
		seen[pl.ID] = true
	}
}

func TestRemoveFolderCleansPlaylists(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "music")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	keepFile := filepath.Join(dir, "keep.mp3")
	dropFile := filepath.Join(sub, "drop.mp3")
	db := DB{
		Version: 1,
		Items: []*Item{
			{ID: "keep", Path: keepFile, Kind: "audio", Title: "Keep"},
			{ID: "drop", Path: dropFile, Kind: "audio", Title: "Drop"},
		},
		Playlists: []*Playlist{{ID: "p", Name: "Mix", Items: []string{"keep", "drop"}}},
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
	if err := lib.RemoveFolder(sub); err != nil {
		t.Fatal(err)
	}
	_, pls, _, _ := lib.Snapshot()
	if len(pls) != 1 || len(pls[0].Items) != 1 || pls[0].Items[0] != "keep" {
		t.Fatalf("playlist after RemoveFolder = %+v", pls)
	}
}
