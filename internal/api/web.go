package api

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// scripts/build.sh copies the built web screens (web/dist) into webdist.
//
//go:embed all:webdist
var webdist embed.FS

const pagePolicy = "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; " +
	"object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

func (s *server) webRoutes() {
	s.route("GET", "/events", s.signed(s.events))
	s.route("POST", "/clip", open(s.clip))
	s.mux.HandleFunc("POST /clip", open(s.clip))
	s.mux.HandleFunc("GET /", s.web)
	s.mux.HandleFunc("GET /api/", func(w http.ResponseWriter, _ *http.Request) {
		fail(w, apiError{http.StatusNotFound, "not_found", "There is no such call."}, nil)
	})
}

func exists(name string) bool {
	info, err := fs.Stat(webdist, "webdist/"+name)
	return err == nil && !info.IsDir()
}

func (s *server) web(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	switch {
	case name == "clip" && exists("clip.html"):
		name = "clip.html"
	case name == "" || name == "clip" || (path.Ext(name) == "" && !strings.HasPrefix(name, "api/")):
		name = "index.html"
	}
	if name == "index.html" && !exists(name) {
		name = "placeholder.html"
	}
	if strings.HasPrefix(path.Base(name), ".") || !exists(name) {
		http.NotFound(w, r)
		return
	}
	header := w.Header()
	header.Set("Content-Security-Policy", pagePolicy)
	if strings.HasPrefix(name, "assets/") { // names contain a hash of the content
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache")
	}
	if path.Ext(name) == ".webmanifest" {
		header.Set("Content-Type", "application/manifest+json")
	}
	content, err := webdist.ReadFile("webdist/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if header.Get("Content-Type") == "" {
		header.Set("Content-Type", contentType(name, content))
	}
	if r.Method != http.MethodHead {
		w.Write(content)
	}
}

func contentType(name string, content []byte) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".json":
		return "application/json"
	}
	return http.DetectContentType(content)
}
