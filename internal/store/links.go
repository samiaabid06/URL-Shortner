package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Link is one shortened URL.
type Link struct {
	ID          string
	Code        string
	OriginalURL string
	UserID      string // empty when made without signing in
	Custom      bool
	Clicks      int64
	CreatedAt   time.Time
}

const linkColumns = `id, code, original_url, COALESCE(user_id, ''), is_custom, clicks, created_at`

func scanLink(row interface{ Scan(...any) error }) (Link, error) {
	var l Link
	var custom, created int64
	err := row.Scan(&l.ID, &l.Code, &l.OriginalURL, &l.UserID, &custom, &l.Clicks, &created)
	l.Custom, l.CreatedAt = custom != 0, time.UnixMilli(created).UTC()
	return l, notFound(err)
}

// CreateLink inserts l, returning ErrCodeTaken if the code is or ever was used.
func (s *Store) CreateLink(ctx context.Context, l Link) error {
	custom := 0
	if l.Custom {
		custom = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO links (id, code, original_url, user_id, is_custom, created_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		l.ID, l.Code, l.OriginalURL, sql.NullString{String: l.UserID, Valid: l.UserID != ""}, custom, l.CreatedAt.UnixMilli())
	if isUniqueViolation(err) {
		return ErrCodeTaken
	}
	return err
}

// FindGenerated returns the owner's existing link to originalURL that has a
// generated code. An empty userID looks among anonymous links.
func (s *Store) FindGenerated(ctx context.Context, userID, originalURL string) (Link, error) {
	return scanLink(s.db.QueryRowContext(ctx,
		`SELECT `+linkColumns+` FROM links
		 WHERE COALESCE(user_id, '') = $1 AND original_url = $2 AND is_custom = 0 AND deleted_at = 0
		 ORDER BY created_at LIMIT 1`, userID, originalURL))
}

// Destination looks up where code points, adding one click when count is true.
func (s *Store) Destination(ctx context.Context, code string, count bool) (string, error) {
	query := `SELECT original_url FROM links WHERE code = $1 AND deleted_at = 0`
	if count {
		query = `UPDATE links SET clicks = clicks + 1 WHERE code = $1 AND deleted_at = 0 RETURNING original_url`
	}
	var dest string
	err := s.db.QueryRowContext(ctx, query, code).Scan(&dest)
	return dest, notFound(err)
}

// ListLinks returns one page of a user's links, newest first, and the number
// of links that match search in total.
func (s *Store) ListLinks(ctx context.Context, userID, search string, limit, offset int) ([]Link, int, error) {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(search)) + "%"
	const where = ` FROM links WHERE user_id = $1 AND deleted_at = 0
		AND (LOWER(original_url) LIKE $2 ESCAPE '\' OR LOWER(code) LIKE $2 ESCAPE '\')`

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+where, userID, pattern).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+linkColumns+where+` ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, userID, pattern, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	links := []Link{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, 0, err
		}
		links = append(links, l)
	}
	return links, total, rows.Err()
}

// DeleteLink removes a link the user owns. The destination is erased and the
// code stays reserved. Links of other users yield ErrNotFound.
func (s *Store) DeleteLink(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE links SET deleted_at = $1, original_url = '' WHERE id = $2 AND user_id = $3 AND deleted_at = 0`,
		time.Now().UnixMilli(), id, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}
