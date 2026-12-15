package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestBGMEndpointAndTokenGuard(t *testing.T) {
	s := &Server{mediaToken: "secret"}
	s.SetBGM(fstest.MapFS{
		"assets/bgm/serene.ogg": {Data: []byte("OggS-test-payload")},
	})
	h := s.MediaHandler()

	// Missing token is rejected on the loopback media server.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/bgm/serene", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("without token: got %d, want 403", w.Code)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/bgm/serene?k=secret", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("with token: got %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "audio/ogg" {
		t.Fatalf("content type = %q, want audio/ogg", ct)
	}
	body, _ := io.ReadAll(w.Body)
	if string(body) != "OggS-test-payload" {
		t.Fatalf("unexpected body %q", body)
	}

	// Unknown track IDs are not served.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/bgm/..%2fsecret?k=secret", nil))
	if w.Code == http.StatusOK {
		t.Fatalf("unknown id should not be served")
	}
}
