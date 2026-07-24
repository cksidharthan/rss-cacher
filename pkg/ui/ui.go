// Package ui serves the embedded Nuxt static build at the application root.
package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// NewHandler returns an http.Handler that serves the embedded Nuxt build
// (see frontend/embed.go for the //go:embed directive). Requests matching a
// real file or directory are served as-is (stdlib handles asset content
// types, directory index.html resolution, etc). Browser navigations with no
// matching file fall back to the SPA shell (200.html) so client-side routing
// can take over; everything else gets the 404 page.
func NewHandler(uiFS embed.FS) (http.Handler, error) {
	dist, err := fs.Sub(uiFS, "dist")
	if err != nil {
		return nil, err
	}
	fileServer := http.FileServerFS(dist)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "."
		}

		if _, err := fs.Stat(dist, name); err == nil {
			fileServer.ServeHTTP(w, r)
			return
		}

		page, status := "404.html", http.StatusNotFound
		if isNavigation(r) {
			page, status = "200.html", http.StatusOK
		}

		body, err := fs.ReadFile(dist, page)
		if err != nil {
			http.Error(w, "404 page not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}), nil
}

// isNavigation reports whether r is a browser navigation to a route (as
// opposed to an asset fetch): a GET/HEAD with no file extension that accepts
// HTML.
func isNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if path.Ext(r.URL.Path) != "" {
		return false
	}
	accept := r.Header.Get("Accept")
	return accept == "" || strings.Contains(accept, "text/html") || strings.Contains(accept, "*/*")
}
