// Package config reads settings from the environment, with safe defaults for
// local development and strict checks for production.
package config

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

type SMTP struct {
	Host, Port, Username, Password, From string
}

func (s SMTP) Configured() bool { return s.Host != "" && s.From != "" }

type Config struct {
	Production  bool
	Host        string
	Port        string
	BaseURL     *url.URL // public origin used to build short links
	DatabaseURL string   // postgres://… or a SQLite file path
	Secret      []byte   // keys the HMAC of sign-in codes
	SMTP        SMTP
	// ClientIP says where the caller's address comes from:
	// "remote" (socket), "forwarded" (last X-Forwarded-For hop) or "vercel".
	ClientIP       string
	AllowedOrigins []string
}

// Addr is the address the HTTP server listens on.
func (c Config) Addr() string { return c.Host + ":" + c.Port }

// SecureCookies reports whether cookies should carry the Secure flag.
func (c Config) SecureCookies() bool { return c.BaseURL.Scheme == "https" }

// Load builds a Config using getenv, normally os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}
	onVercel := getenv("VERCEL") != ""

	defaultEnv := "development"
	if onVercel || getenv("RENDER") != "" {
		defaultEnv = "production"
	}
	env := get("APP_ENV", defaultEnv)
	if env != "development" && env != "production" {
		return Config{}, fmt.Errorf("APP_ENV must be development or production, got %q", env)
	}

	c := Config{
		Production:  env == "production",
		Port:        get("PORT", "3000"),
		DatabaseURL: get("DATABASE_URL", "data/tiny-url.db"),
		ClientIP:    "remote",
		SMTP: SMTP{
			Host:     get("SMTP_HOST", ""),
			Port:     get("SMTP_PORT", "587"),
			Username: get("SMTP_USERNAME", ""),
			Password: get("SMTP_PASSWORD", ""),
			From:     get("SMTP_FROM", ""),
		},
	}

	// Local runs stay off the network unless HOST says otherwise.
	if c.Host = get("HOST", ""); c.Host == "" && !c.Production {
		c.Host = "127.0.0.1"
	}

	base := get("BASE_URL", "")
	if base == "" {
		if host := getenv("VERCEL_PROJECT_PRODUCTION_URL"); host != "" {
			base = "https://" + host
		} else if c.Production {
			return Config{}, errors.New("BASE_URL is required in production, e.g. https://links.example.com")
		} else {
			base = "http://localhost:" + c.Port
		}
	}
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
		return Config{}, fmt.Errorf("BASE_URL must be an origin like https://links.example.com, got %q", base)
	}
	c.BaseURL = u

	if onVercel && !IsPostgres(c.DatabaseURL) {
		return Config{}, errors.New("DATABASE_URL must be a postgres:// URL on Vercel: its file system is not persistent")
	}

	switch secret := getenv("APP_SECRET"); {
	case len(secret) >= 32:
		c.Secret = []byte(secret)
	case secret != "":
		return Config{}, errors.New("APP_SECRET must be at least 32 characters")
	case c.Production:
		return Config{}, errors.New("APP_SECRET is required in production (at least 32 random characters)")
	default:
		// Random per process: pending codes stop working after a dev restart.
		b := make([]byte, 32)
		rand.Read(b)
		c.Secret = []byte(hex.EncodeToString(b))
	}

	if onVercel {
		c.ClientIP = "vercel"
	} else if get("TRUST_PROXY", "false") == "true" {
		c.ClientIP = "forwarded"
	}
	for _, o := range strings.Split(getenv("ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			c.AllowedOrigins = append(c.AllowedOrigins, o)
		}
	}
	return c, nil
}

// IsPostgres reports whether dsn selects PostgreSQL rather than SQLite.
func IsPostgres(dsn string) bool {
	return strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
}

// LoadDotEnv copies KEY=VALUE lines from path into the environment. Variables
// that are already set win, and a missing file is not an error.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, value)
		}
	}
	return sc.Err()
}
