package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

type asset struct {
	body []byte
	kind string
	etag string
}

var contentTypes = map[string]string{ // the operating system's table can't be relied on
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8",
	".svg": "image/svg+xml", ".woff2": "font/woff2", ".png": "image/png", ".txt": "text/plain; charset=utf-8",
}

func loadAssets(site fs.FS) (map[string]asset, error) {
	assets := map[string]asset{}
	err := fs.WalkDir(site, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(site, name)
		if err != nil {
			return err
		}
		kind := contentTypes[path.Ext(name)]
		if kind == "" {
			kind = mime.TypeByExtension(path.Ext(name))
		}
		sum := sha256.Sum256(body)
		assets[name] = asset{body, kind, `"` + hex.EncodeToString(sum[:8]) + `"`}
		return nil
	})
	return assets, err
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	a, ok := s.assets[strings.TrimPrefix(r.URL.Path, "/")]
	if !ok {
		s.page("404.html", http.StatusNotFound)(w, r)
		return
	}
	w.Header().Set("Content-Type", a.kind)
	w.Header().Set("ETag", a.etag)
	if strings.HasSuffix(r.URL.Path, ".woff2") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, no-cache") // revalidate, so deploys show at once
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(a.body))
}

func (s *Server) page(name string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(status)
		w.Write(s.assets[name].body)
	}
}

func (s *Server) dashboardPage(w http.ResponseWriter, r *http.Request) {
	s.pageFor(w, r, true, "dashboard.html", "/signin")
}

func (s *Server) signInPage(w http.ResponseWriter, r *http.Request) {
	s.pageFor(w, r, false, "signin.html", "/dashboard")
}

// pageFor serves name if the visitor's signed-in state matches, or redirects.
func (s *Server) pageFor(w http.ResponseWriter, r *http.Request, wantSignedIn bool, name, otherwise string) {
	_, signedIn, err := s.currentUser(r)
	if err != nil {
		s.oops(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if signedIn != wantSignedIn {
		http.Redirect(w, r, otherwise, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(s.assets[name].body)
}
