package links

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeURLAccepts(t *testing.T) {
	cases := map[string]string{
		"https://example.com":                   "https://example.com/",
		"  example.com/a?b=c#d ":                "https://example.com/a?b=c#d",
		"HTTP://EXAMPLE.com:80/Path":            "http://example.com/Path",
		"https://example.com:443/":              "https://example.com/",
		"example.com:8080/x":                    "https://example.com:8080/x",
		"https://example.com/a%2Fb?u=http://x/": "https://example.com/a%2Fb?u=http://x/",
		"https://bücher.example/x":              "https://xn--bcher-kva.example/x",
		"https://my_app.example.com/":           "https://my_app.example.com/",
		"https://8.8.8.8/":                      "https://8.8.8.8/",
		"https://[2606:4700:4700::1111]/":       "https://[2606:4700:4700::1111]/",
	}
	for in, want := range cases {
		if got, err := NormalizeURL(in); err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestNormalizeURLRejects(t *testing.T) {
	cases := map[string]error{
		"":                                ErrEmpty,
		"   ":                             ErrEmpty,
		"hello":                           ErrInvalid,
		"https://":                        ErrInvalid,
		"https://exa mple.com":            ErrInvalid,
		"https://example.com/\r\nX-Evil:": ErrInvalid,
		`https:\\example.com`:             ErrInvalid,
		"https://example.com/\u202egpj":   ErrInvalid,
		"javascript:alert(1)":             ErrScheme,
		"data:text/html,<script>":         ErrScheme,
		"file:///etc/passwd":              ErrScheme,
		"ftp://example.com/":              ErrScheme,
		"mailto:a@example.com":            ErrScheme,
		"https://bank.com@evil.example/":  ErrCredentials,
		"http://localhost:3000/":          ErrPrivate,
		"http://127.0.0.1/":               ErrPrivate,
		"http://10.0.0.1/":                ErrPrivate,
		"http://192.168.1.1/admin":        ErrPrivate,
		"http://169.254.169.254/latest":   ErrPrivate,
		"http://100.64.0.1/":              ErrPrivate,
		"http://[::1]/":                   ErrPrivate,
		"http://[::ffff:127.0.0.1]/":      ErrPrivate,
		"http://printer.local/":           ErrPrivate,
		"http://127.1/":                   ErrInvalid,
		"http://0x7f.0.0.1/":              ErrInvalid,
		"http://2130706433/":              ErrInvalid,
		"https://example.com/" + strings.Repeat("a", MaxURLLength): ErrTooLong,
	}
	for in, want := range cases {
		if got, err := NormalizeURL(in); !errors.Is(err, want) {
			t.Errorf("NormalizeURL(%.60q) = %q, %v; want error %v", in, got, err, want)
		}
	}
}

func TestNormalizeAlias(t *testing.T) {
	if got, err := NormalizeAlias(" Spring-Sale_26 "); err != nil || got != "spring-sale_26" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "ab", "-abc", "abc-", "a/b", "a b c", "héllo", "a.b", strings.Repeat("a", 33)} {
		if _, err := NormalizeAlias(bad); !errors.Is(err, ErrAlias) {
			t.Errorf("NormalizeAlias(%q) error = %v", bad, err)
		}
	}
	if _, err := NormalizeAlias("Dashboard"); !errors.Is(err, ErrReserved) {
		t.Errorf("reserved alias error = %v", err)
	}
}

func TestNewCodeIsUniqueAndClean(t *testing.T) {
	seen := map[string]bool{}
	for range 10_000 {
		c := NewCode()
		if len(c) != CodeLength || strings.Trim(c, alphabet) != "" {
			t.Fatalf("bad code %q", c)
		}
		if seen[c] {
			t.Fatalf("code %q repeated within 10,000 draws", c)
		}
		seen[c] = true
	}
}
