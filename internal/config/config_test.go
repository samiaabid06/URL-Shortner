package config

import (
	"strings"
	"testing"
)

func env(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestDevelopmentDefaults(t *testing.T) {
	c, err := Load(env())
	if err != nil {
		t.Fatal(err)
	}
	if c.Production || c.Addr() != "127.0.0.1:3000" || c.BaseURL.String() != "http://localhost:3000" || len(c.Secret) < 32 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestProductionRefusesUnsafeConfig(t *testing.T) {
	secret := strings.Repeat("s", 32)
	bad := map[string]func(string) string{
		"no base url":      env("APP_ENV", "production", "APP_SECRET", secret),
		"no secret":        env("APP_ENV", "production", "BASE_URL", "https://x.example"),
		"short secret":     env("APP_ENV", "production", "BASE_URL", "https://x.example", "APP_SECRET", "short"),
		"base with path":   env("BASE_URL", "https://x.example/app"),
		"sqlite on vercel": env("VERCEL", "1", "BASE_URL", "https://x.example", "APP_SECRET", secret),
		"unknown env":      env("APP_ENV", "staging"),
	}
	for name, e := range bad {
		if _, err := Load(e); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestVercelDefaults(t *testing.T) {
	c, err := Load(env("VERCEL", "1", "VERCEL_PROJECT_PRODUCTION_URL", "x.vercel.app",
		"APP_SECRET", strings.Repeat("s", 32), "DATABASE_URL", "postgres://u:p@h/db"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Production || c.BaseURL.String() != "https://x.vercel.app" || !c.SecureCookies() || c.ClientIP != "vercel" {
		t.Fatalf("unexpected config: %+v", c)
	}
}
