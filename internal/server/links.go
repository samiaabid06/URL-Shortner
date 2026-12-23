package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/samiaabid06/URL-Shortner/internal/links"
	"github.com/samiaabid06/URL-Shortner/internal/qr"
	"github.com/samiaabid06/URL-Shortner/internal/store"
)

// linkJSON keeps the field names of the original URL type.
type linkJSON struct {
	ID           string    `json:"id"`
	Code         string    `json:"code"`
	OriginalURL  string    `json:"original_url"`
	ShortURL     string    `json:"short_url"`
	Custom       bool      `json:"custom"`
	Clicks       int64     `json:"clicks"`
	CreationDate time.Time `json:"creation_date"`
}

func (s *Server) linkJSON(l store.Link) linkJSON {
	return linkJSON{l.ID, l.Code, l.OriginalURL, s.cfg.BaseURL.String() + "/" + l.Code, l.Custom, l.Clicks, l.CreatedAt}
}

// shorten creates a link. Submitting the same URL again without an alias
// returns the existing link with 200 instead of 201.
func (s *Server) shorten(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL   string `json:"url"`
		Alias string `json:"alias"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	dest, err := links.NormalizeURL(in.URL)
	if s.pointsHere(in.URL) {
		s.fail(w, http.StatusUnprocessableEntity, "That link already points to this site, so there's nothing to shorten.")
		return
	}
	if err != nil {
		s.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	user, signedIn, err := s.currentUser(r)
	if err != nil {
		s.oops(w, r, err)
		return
	}
	link := store.Link{ID: uuid.NewString(), OriginalURL: dest, UserID: user.ID, CreatedAt: time.Now().UTC()}

	if strings.TrimSpace(in.Alias) != "" {
		if !signedIn {
			s.fail(w, http.StatusUnauthorized, "Sign in to choose a custom ending.")
			return
		}
		if link.Code, err = links.NormalizeAlias(in.Alias); err != nil {
			s.fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		link.Custom = true
		switch err := s.store.CreateLink(r.Context(), link); {
		case errors.Is(err, store.ErrCodeTaken):
			s.fail(w, http.StatusConflict, "That ending is already taken. Please choose another.")
		case err != nil:
			s.oops(w, r, err)
		default:
			s.respond(w, http.StatusCreated, s.linkJSON(link))
		}
		return
	}

	existing, err := s.store.FindGenerated(r.Context(), user.ID, dest)
	if err == nil {
		out := s.linkJSON(existing)
		if !signedIn {
			out.Clicks = 0 // other visitors may share this link
		}
		s.respond(w, http.StatusOK, out)
		return
	}
	if !errors.Is(err, store.ErrNotFound) {
		s.oops(w, r, err)
		return
	}
	for range 5 {
		link.Code = links.NewCode()
		if err = s.store.CreateLink(r.Context(), link); !errors.Is(err, store.ErrCodeTaken) {
			break
		}
	}
	if err != nil {
		s.oops(w, r, fmt.Errorf("create link: %w", err))
		return
	}
	s.respond(w, http.StatusCreated, s.linkJSON(link))
}

// pointsHere reports whether raw is a URL on this site.
func (s *Server) pointsHere(raw string) bool {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && s.ownHost(u.Host)
}

// redirect sends a visitor to a link's destination and counts the click.
func (s *Server) redirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	// Link previews that only ask for headers, and speculative loads, aren't visits.
	count := r.Method == http.MethodGet && !strings.Contains(r.Header.Get("Sec-Purpose")+r.Header.Get("Purpose"), "prefetch")

	dest, err := s.store.Destination(r.Context(), code, count)
	if lower := strings.ToLower(code); errors.Is(err, store.ErrNotFound) && lower != code {
		dest, err = s.store.Destination(r.Context(), lower, count) // aliases ignore case
	}
	if errors.Is(err, store.ErrNotFound) {
		s.page("404.html", http.StatusNotFound)(w, r)
		return
	}
	if err != nil {
		s.oops(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // every visit must reach us to be counted
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request, user store.User) {
	q := r.URL.Query()
	limit, offset := intParam(q, "limit", 25), intParam(q, "offset", 0)
	if limit < 1 || limit > 100 || offset < 0 {
		s.fail(w, http.StatusBadRequest, "limit must be 1 to 100 and offset can't be negative.")
		return
	}
	found, total, err := s.store.ListLinks(r.Context(), user.ID, strings.TrimSpace(q.Get("q")), limit, offset)
	if err != nil {
		s.oops(w, r, err)
		return
	}
	out := make([]linkJSON, len(found))
	for i, l := range found {
		out[i] = s.linkJSON(l)
	}
	s.respond(w, http.StatusOK, map[string]any{"links": out, "total": total})
}

func intParam(q url.Values, key string, fallback int) int {
	if q.Get(key) == "" {
		return fallback
	}
	n, err := strconv.Atoi(q.Get(key))
	if err != nil {
		return -1
	}
	return n
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request, user store.User) {
	switch err := s.store.DeleteLink(r.Context(), user.ID, r.PathValue("id")); {
	case errors.Is(err, store.ErrNotFound):
		s.fail(w, http.StatusNotFound, "That link doesn't exist or was already deleted.")
	case err != nil:
		s.oops(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// qrCode answers with a PNG. The X-QR-Content header holds the encoded URL.
func (s *Server) qrCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL  string `json:"url"`
		Size int    `json:"size"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	content := strings.TrimSpace(in.URL)
	if !s.pointsHere(content) || !strings.Contains(content, "://") {
		var err error
		if content, err = links.NormalizeURL(in.URL); err != nil {
			s.fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	} else if u, err := url.Parse(content); err == nil && len(content) <= links.MaxURLLength {
		content = u.String() // our own links are fine, even on localhost
	} else {
		s.fail(w, http.StatusUnprocessableEntity, links.ErrTooLong.Error())
		return
	}
	if in.Size == 0 {
		in.Size = qr.DefaultSize
	}
	if in.Size < qr.MinSize || in.Size > qr.MaxSize {
		s.fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("size must be between %d and %d pixels.", qr.MinSize, qr.MaxSize))
		return
	}
	png, err := qr.PNG(content, in.Size)
	if err != nil {
		s.oops(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-QR-Content", content)
	w.Write(png)
}
