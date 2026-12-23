package store

import (
	"context"
	"time"
)

type User struct {
	ID    string
	Email string
}

// Challenge is one emailed sign-in code waiting to be confirmed.
type Challenge struct {
	ID        string
	Email     string
	CodeHash  string
	ExpiresAt time.Time
}

// CreateChallenge stores c and clears out sign-in state that is long expired.
func (s *Store) CreateChallenge(ctx context.Context, c Challenge) error {
	now := time.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_challenges WHERE expires_at < $1`, now.Add(-24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < $1`, now.UnixMilli()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO login_challenges (id, email, code_hash, created_at, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		c.ID, c.Email, c.CodeHash, now.UnixMilli(), c.ExpiresAt.UnixMilli())
	return err
}

// CountChallenges says how many codes were requested for email since t.
func (s *Store) CountChallenges(ctx context.Context, email string, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM login_challenges WHERE email = $1 AND created_at > $2`, email, since.UnixMilli()).Scan(&n)
	return n, err
}

// AttemptChallenge spends one attempt and returns the challenge, or ErrNotFound
// if it is unknown, used, expired or out of attempts. Counting before comparing
// means parallel guesses can't exceed the limit.
func (s *Store) AttemptChallenge(ctx context.Context, id string, maxAttempts int) (Challenge, error) {
	c := Challenge{ID: id}
	err := s.db.QueryRowContext(ctx,
		`UPDATE login_challenges SET attempts = attempts + 1
		 WHERE id = $1 AND used_at = 0 AND attempts < $2 AND expires_at > $3
		 RETURNING email, code_hash`, id, maxAttempts, time.Now().UnixMilli()).Scan(&c.Email, &c.CodeHash)
	return c, notFound(err)
}

// ConsumeChallenge marks a challenge used. Only one caller can succeed.
func (s *Store) ConsumeChallenge(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE login_challenges SET used_at = $1 WHERE id = $2 AND used_at = 0`, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertUser returns the user with this email, creating them with newID if new.
func (s *Store) UpsertUser(ctx context.Context, newID, email string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO users (id, email, created_at) VALUES ($1, $2, $3)
		 ON CONFLICT (email) DO UPDATE SET email = excluded.email
		 RETURNING id, email`, newID, email, time.Now().UnixMilli()).Scan(&u.ID, &u.Email)
	return u, err
}

func (s *Store) CreateSession(ctx context.Context, tokenHash, userID string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES ($1, $2, $3, $4)`,
		tokenHash, userID, time.Now().UnixMilli(), expires.UnixMilli())
	return err
}

// SessionUser returns the user behind an unexpired session.
func (s *Store) SessionUser(ctx context.Context, tokenHash string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx,
		`SELECT u.id, u.email FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.expires_at > $2`, tokenHash, time.Now().UnixMilli()).Scan(&u.ID, &u.Email)
	return u, notFound(err)
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}
