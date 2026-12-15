package server

import "net/http"

// FileFilter is one entry of the native open-file dialog filter list.
type FileFilter struct {
	DisplayName string `json:"displayName"`
	Pattern     string `json:"pattern"`
}

// DialogProvider opens the platform's native file and folder pickers.
// It is implemented by the desktop host and is unavailable in the headless
// dev server, where the frontend falls back to manual input.
type DialogProvider interface {
	ChooseFolder(title string) (string, error)
	ChooseFile(title string, filters []FileFilter) (string, error)
}

// SetDialogs installs the native dialog provider used by the UI.
func (s *Server) SetDialogs(d DialogProvider) {
	s.Dialogs = d
}

// apiChooseFolder opens the system folder picker and returns the selection.
func (s *Server) apiChooseFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	_ = decodeJSON(r, &body)
	if s.Dialogs == nil {
		writeErr(w, 501, "native dialogs unavailable")
		return
	}
	path, err := s.Dialogs.ChooseFolder(body.Title)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"path": path, "cancelled": path == ""})
}

// apiChooseFile opens the system file picker and returns the selection.
func (s *Server) apiChooseFile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title   string       `json:"title"`
		Filters []FileFilter `json:"filters"`
	}
	_ = decodeJSON(r, &body)
	if s.Dialogs == nil {
		writeErr(w, 501, "native dialogs unavailable")
		return
	}
	path, err := s.Dialogs.ChooseFile(body.Title, body.Filters)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"path": path, "cancelled": path == ""})
}
