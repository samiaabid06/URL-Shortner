-- Runs unchanged on SQLite and PostgreSQL. Times are Unix milliseconds.

CREATE TABLE users (
    id         TEXT PRIMARY KEY,
    email      TEXT NOT NULL UNIQUE,
    created_at BIGINT NOT NULL
);

-- user_id is NULL for links made without signing in.
-- Deleted links keep their row so that a code is never handed to someone else.
CREATE TABLE links (
    id           TEXT PRIMARY KEY,
    code         TEXT NOT NULL UNIQUE,
    original_url TEXT NOT NULL,
    user_id      TEXT REFERENCES users (id) ON DELETE CASCADE,
    is_custom    INTEGER NOT NULL DEFAULT 0,
    clicks       BIGINT NOT NULL DEFAULT 0,
    created_at   BIGINT NOT NULL,
    deleted_at   BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX links_by_user ON links (user_id, created_at);

-- code_hash is an HMAC of the emailed code, never the code itself.
CREATE TABLE login_challenges (
    id         TEXT PRIMARY KEY,
    email      TEXT NOT NULL,
    code_hash  TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    created_at BIGINT NOT NULL,
    expires_at BIGINT NOT NULL,
    used_at    BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX login_challenges_by_email ON login_challenges (email, created_at);

-- token_hash is the SHA-256 of the session cookie.
CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at BIGINT NOT NULL,
    expires_at BIGINT NOT NULL
);
