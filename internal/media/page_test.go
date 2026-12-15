package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExtractVideoSrcResolved(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<!doctype html><html><head><title>Demo Page</title></head>
			<body><video controls src="/media/clip.mp4"></video></body></html>`))
		default:
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("not really a video"))
		}
	}))
	defer srv.Close()

	mediaURL, title, ok := ResolveEmbeddedMedia(context.Background(), srv.URL+"/page")
	if !ok {
		t.Fatal("expected embedded media to be found")
	}
	if want := srv.URL + "/media/clip.mp4"; mediaURL != want {
		t.Fatalf("mediaURL = %q, want %q", mediaURL, want)
	}
	if title != "Demo Page" {
		t.Fatalf("title = %q", title)
	}
}

func TestExtractOpenGraphAndSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/watch" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head>
				<meta property="og:title" content="OG Title">
				<meta property="og:video:secure_url" content="https://cdn.example.com/v/stream.m3u8">
				</head><body></body></html>`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	mediaURL, title, ok := ResolveEmbeddedMedia(context.Background(), srv.URL+"/watch")
	if !ok || mediaURL != "https://cdn.example.com/v/stream.m3u8" {
		t.Fatalf("got %q ok=%v", mediaURL, ok)
	}
	if title != "OG Title" {
		t.Fatalf("title = %q", title)
	}
}

func TestExtractHLSLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head>
			<link rel="alternate" type="application/x-mpegURL" href="live/index.m3u8">
			</head></html>`))
	}))
	defer srv.Close()

	mediaURL, _, ok := ResolveEmbeddedMedia(context.Background(), srv.URL+"/index.html")
	if !ok || mediaURL != srv.URL+"/live/index.m3u8" {
		t.Fatalf("got %q ok=%v", mediaURL, ok)
	}
}

func TestExtractSourceInVideo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><body><video>
			<source src="a.webm" type="video/webm">
			<source src="b.mp4" type="video/mp4">
			</video></body></html>`))
	}))
	defer srv.Close()

	mediaURL, _, ok := ResolveEmbeddedMedia(context.Background(), srv.URL+"/p")
	if !ok || mediaURL != srv.URL+"/a.webm" {
		t.Fatalf("got %q ok=%v", mediaURL, ok)
	}
}

func TestNoMediaInHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Nothing</title></head><body><p>hello</p></body></html>`))
	}))
	defer srv.Close()

	_, _, ok := ResolveEmbeddedMedia(context.Background(), srv.URL+"/plain")
	if ok {
		t.Fatal("expected no media")
	}
}

func TestDirectMediaUnchanged(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte("ID3fake"))
	}))
	defer srv.Close()

	mediaURL, _, ok := ResolveEmbeddedMedia(context.Background(), srv.URL+"/song.mp3")
	if ok || mediaURL != srv.URL+"/song.mp3" {
		t.Fatalf("direct media resolved unexpectedly: %q ok=%v", mediaURL, ok)
	}
}
