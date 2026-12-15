package server

import (
	"net/http"
	"os"

	"prismplayer/internal/assoc"
)

func (s *Server) assocPayload() map[string]any {
	exe, _ := os.Executable()
	return map[string]any{
		"exe":    exe,
		"groups": assoc.Groups(),
		"items":  assoc.List(exe),
	}
}

func (s *Server) apiAssociations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.assocPayload())
}

func (s *Server) apiAssociationsApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enable  []string `json:"enable"`
		Disable []string `json:"disable"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid payload")
		return
	}
	exe, _ := os.Executable()
	if len(body.Disable) > 0 {
		if err := assoc.Apply(exe, body.Disable, false); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	if len(body.Enable) > 0 {
		if err := assoc.Apply(exe, body.Enable, true); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, 200, s.assocPayload())
}
