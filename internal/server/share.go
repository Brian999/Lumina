package server

import (
	"net/http"
	"os"

	"prismplayer/internal/share"
)

func (s *Server) apiShareFiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Paths) == 0 {
		writeErr(w, 400, "paths required")
		return
	}
	var existing []string
	for _, p := range body.Paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			existing = append(existing, p)
		}
	}
	if len(existing) == 0 {
		writeErr(w, 404, "file not found")
		return
	}
	if err := share.CopyFiles(existing); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(existing)})
}

func (s *Server) apiCopyText(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid payload")
		return
	}
	if err := share.CopyText(body.Text); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
