// Package server is the HTTP layer: pages, the JSON API and redirects.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/samiaabid06/URL-Shortner/internal/config"
	"github.com/samiaabid06/URL-Shortner/internal/mail"
	"github.com/samiaabid06/URL-Shortner/internal/store"
)

type Server struct {
	cfg     config.Config
	store   *store.Store
	mail    mail.Sender // nil when email isn't configured in production
	log     *slog.Logger
	limits  *limiter
	assets  map[string]asset
	devMail bool
}

// New wires up all routes. site holds the HTML pages and the static folder.
func New(cfg config.Config, st *store.Store, sender mail.Sender, site fs.FS, log *slog.Logger) (http.Handler, error) {
	assets, err := loadAssets(site)
	if err != nil {
		return nil, err
	}
	_, dev := sender.(mail.Console)
	s := &Server{cfg: cfg, store: st, mail: sender, log: log, limits: newLimiter(), assets: assets, devMail: dev}

	mux := http.NewServeMux()

	// Pages
	mux.HandleFunc("GET /{$}", s.page("index.html", http.StatusOK))
	mux.HandleFunc("GET /signin", s.signInPage)
	mux.HandleFunc("GET /dashboard", s.dashboardPage)
	mux.HandleFunc("GET /static/", s.static)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/img/favicon.svg", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("User-agent: *\nDisallow: /api/\nDisallow: /dashboard\n"))
	})
	mux.HandleFunc("GET /healthz", s.health)

	// API
	mux.HandleFunc("POST /api/shorten", s.limited("shorten", 30, time.Minute, s.shorten))
	mux.HandleFunc("POST /api/qr", s.limited("qr", 60, time.Minute, s.qrCode))
	mux.HandleFunc("POST /api/auth/email", s.limited("email", 10, 10*time.Minute, s.requestCode))
	mux.HandleFunc("POST /api/auth/verify", s.limited("verify", 30, 10*time.Minute, s.verifyCode))
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/links", s.requireUser(s.listLinks))
	mux.HandleFunc("DELETE /api/links/{id}", s.requireUser(s.deleteLink))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, http.StatusNotFound, "No such API endpoint.")
	})

	// Short links. The two older paths come from the first version of the API.
	mux.HandleFunc("GET /{code}", s.redirect)
	mux.HandleFunc("GET /redirect/{code}", s.redirect)
	mux.HandleFunc("POST /shorten", s.limited("shorten", 30, time.Minute, s.shorten))
	mux.HandleFunc("/", s.page("404.html", http.StatusNotFound))

	// Reject state-changing requests that a browser sends from other sites.
	csrf := http.NewCrossOriginProtection()
	for _, origin := range append([]string{cfg.BaseURL.String()}, cfg.AllowedOrigins...) {
		if err := csrf.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, http.StatusForbidden, "Cross-site requests aren't allowed.")
	}))

	return s.logged(s.secured(s.cors(csrf.Handler(mux)))), nil
}

// ---- middleware ----

func (s *Server) secured(next http.Handler) http.Handler {
	const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; " +
		"img-src 'self' blob: data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if s.cfg.SecureCookies() {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// cors opens the two public endpoints to ALLOWED_ORIGINS. Cookies are never
// allowed across origins.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/shorten" || r.URL.Path == "/api/qr" {
			w.Header().Add("Vary", "Origin")
			if origin := r.Header.Get("Origin"); slices.Contains(s.cfg.AllowedOrigins, origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				if r.Method == http.MethodOptions {
					w.Header().Set("Access-Control-Allow-Methods", "POST")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (s *Server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, rec := time.Now(), &statusRecorder{w, http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				s.log.Error("panic", "path", r.URL.Path, "value", p)
				s.fail(rec, http.StatusInternalServerError, "Something went wrong on our side. Please try again.")
			}
			s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(rec, r)
	})
}

// ---- helpers ----

func (s *Server) respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// fail sends a message that is safe to show to the user.
func (s *Server) fail(w http.ResponseWriter, status int, message string) {
	s.respond(w, status, map[string]string{"error": message})
}

// oops logs an unexpected error and hides its details from the client.
func (s *Server) oops(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, context.Canceled) {
		s.log.Error("request failed", "path", r.URL.Path, "err", err)
	}
	s.fail(w, http.StatusInternalServerError, "Something went wrong on our side. Please try again.")
}

func (s *Server) decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		s.fail(w, http.StatusUnsupportedMediaType, "Send the request as application/json.")
		return false
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(into)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		s.fail(w, http.StatusRequestEntityTooLarge, "That request is too large.")
	case err != nil:
		s.fail(w, http.StatusBadRequest, "The request body isn't valid JSON.")
	}
	return err == nil
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.log.Error("health check", "err", err)
		s.fail(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	s.respond(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ownHost(host string) bool {
	return strings.EqualFold(host, s.cfg.BaseURL.Host)
}
