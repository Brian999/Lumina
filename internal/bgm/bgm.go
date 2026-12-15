// Package bgm describes the built-in slideshow background music tracks.
// Audio files are embedded at build time from assets/bgm (see main.go) and
// synthesised by scripts/musicgen.py using traditional Chinese instruments.
package bgm

// Track is one built-in background piece. Title and instrument labels are
// localised in the frontend by track ID; mood/instruments remain available for
// other clients.
type Track struct {
	ID          string   `json:"id"`
	Mood        string   `json:"mood"`
	Instruments []string `json:"instruments"`
}

var tracks = []Track{
	{ID: "serene", Mood: "serene", Instruments: []string{"guzheng", "xiao"}},
	{ID: "leisure", Mood: "leisure", Instruments: []string{"guqin", "dizi"}},
	{ID: "brisk", Mood: "brisk", Instruments: []string{"pipa", "dizi", "woodblock"}},
	{ID: "joyful", Mood: "joyful", Instruments: []string{"dizi", "guzheng", "bells"}},
	{ID: "tense", Mood: "tense", Instruments: []string{"erhu", "pipa", "drum"}},
	{ID: "festive", Mood: "festive", Instruments: []string{"suona", "gongs", "guzheng"}},
}

// Tracks returns a copy of the built-in track list.
func Tracks() []Track {
	out := make([]Track, len(tracks))
	for i, t := range tracks {
		cp := t
		cp.Instruments = append([]string(nil), t.Instruments...)
		out[i] = cp
	}
	return out
}

// Find returns the track with the given ID.
func Find(id string) (Track, bool) {
	for _, t := range tracks {
		if t.ID == id {
			cp := t
			cp.Instruments = append([]string(nil), t.Instruments...)
			return cp, true
		}
	}
	return Track{}, false
}
