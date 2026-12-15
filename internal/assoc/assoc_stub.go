//go:build !windows

package assoc

// Info describes one file type in the association UI.
type Info struct {
	Ext        string `json:"ext"`
	Group      string `json:"group"`
	Associated bool   `json:"associated"`
}

// GroupInfo groups extensions for display.
type GroupInfo struct {
	ID   string   `json:"id"`
	Exts []string `json:"exts"`
}

// Groups returns an empty catalogue outside Windows.
func Groups() []GroupInfo { return nil }

// List returns no associations outside Windows.
func List(exe string) []Info { return []Info{} }

// Apply is a no-op outside Windows.
func Apply(exe string, exts []string, on bool) error { return nil }
