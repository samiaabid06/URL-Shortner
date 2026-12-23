package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/samiaabid06/URL-Shortner/internal/store"
)

const (
	codeTTL         = 10 * time.Minute
	codeMaxAttempts = 5
	codesPerHour    = 5 // per email address
	sessionTTL      = 30 * 24 * time.Hour
)

// requestCode emails a six-digit code. The answer carries a challenge ID that
// must accompany the code, so a code is useless outside the browser that asked.
func (s *Server) requestCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		s.fail(w, http.StatusUnprocessableEntity, "Enter a valid email address.")
		return
	}
	if s.mail == nil {
		s.fail(w, http.StatusServiceUnavailable, "Email sign-in isn't set up on this server yet.")
		return
	}
	n, err := s.store.CountChallenges(r.Context(), email, time.Now().Add(-time.Hour))
	if err != nil {
		s.oops(w, r, err)
		return
	}
	if n >= codesPerHour {
		s.fail(w, http.StatusTooManyRequests, "Too many codes requested for this address. Try again in an hour.")
		return
	}

	num, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		s.oops(w, r, err)
		return
	}
	code := fmt.Sprintf("%06d", num)
	c := store.Challenge{ID: rand.Text(), Email: email, ExpiresAt: time.Now().Add(codeTTL)}
	c.CodeHash = s.codeHash(c.ID, code)
	if err := s.store.CreateChallenge(r.Context(), c); err != nil {
		s.oops(w, r, err)
		return
	}
	if err := s.mail.SendCode(r.Context(), email, code, codeTTL); err != nil {
		s.log.Error("send sign-in code", "err", err)
		s.fail(w, http.StatusBadGateway, "We couldn't send the email. Please try again in a moment.")
		return
	}
	s.respond(w, http.StatusOK, map[string]any{
		"challenge_id": c.ID,
		"email":        email,
		"expires_in":   int(codeTTL.Seconds()),
		"dev_mode":     s.devMail, // the code is in the server log, not in an inbox
	})
}

func (s *Server) verifyCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	const rejected = "That code is wrong or has expired. Check it, or request a new one."
	c, err := s.store.AttemptChallenge(r.Context(), in.ChallengeID, codeMaxAttempts)
	if err == nil {
		if !hmac.Equal([]byte(c.CodeHash), []byte(s.codeHash(c.ID, strings.TrimSpace(in.Code)))) {
			err = store.ErrNotFound
		} else {
			err = s.store.ConsumeChallenge(r.Context(), c.ID)
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		s.fail(w, http.StatusUnauthorized, rejected)
		return
	}
	if err != nil {
		s.oops(w, r, err)
		return
	}

	user, err := s.store.UpsertUser(r.Context(), uuid.NewString(), c.Email)
	if err != nil {
		s.oops(w, r, err)
		return
	}
	token := rand.Text() + rand.Text()
	if err := s.store.CreateSession(r.Context(), tokenHash(token), user.ID, time.Now().Add(sessionTTL)); err != nil {
		s.oops(w, r, err)
		return
	}
	s.setSessionCookie(w, token, int(sessionTTL.Seconds()))
	s.respond(w, http.StatusOK, map[string]string{"email": user.Email})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(s.cookieName()); err == nil {
		if err := s.store.DeleteSession(r.Context(), tokenHash(cookie.Value)); err != nil {
			s.oops(w, r, err)
			return
		}
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// me tells the pages who is signed in. Being signed out is not an error.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, signedIn, err := s.currentUser(r)
	if err != nil {
		s.oops(w, r, err)
		return
	}
	s.respond(w, http.StatusOK, map[string]any{"signed_in": signedIn, "email": user.Email})
}

func (s *Server) currentUser(r *http.Request) (store.User, bool, error) {
	cookie, err := r.Cookie(s.cookieName())
	if err != nil {
		return store.User{}, false, nil
	}
	user, err := s.store.SessionUser(r.Context(), tokenHash(cookie.Value))
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, false, nil
	}
	return user, err == nil, err
}

func (s *Server) requireUser(next func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, signedIn, err := s.currentUser(r)
		switch {
		case err != nil:
			s.oops(w, r, err)
		case !signedIn:
			s.fail(w, http.StatusUnauthorized, "Please sign in first.")
		default:
			next(w, r, user)
		}
	}
}

func (s *Server) cookieName() string {
	if s.cfg.SecureCookies() {
		return "__Host-session" // browsers then insist on Secure and this exact host
	}
	return "session"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
}

// codeHash is keyed, because a plain hash of six digits is trivial to reverse.
func (s *Server) codeHash(challengeID, code string) string {
	m := hmac.New(sha256.New, s.cfg.Secret)
	m.Write([]byte(challengeID + ":" + code))
	return hex.EncodeToString(m.Sum(nil))
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func normalizeEmail(raw string) (string, bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	addr, err := netmail.ParseAddress(raw)
	if err != nil || addr.Address != raw || len(raw) > 254 || strings.ContainsAny(raw, "\"<> \r\n") {
		return "", false
	}
	return raw, strings.Contains(raw[strings.LastIndexByte(raw, '@')+1:], ".")
}
