// Package links holds the rules for destinations, aliases and short codes.
package links

import (
	"crypto/rand"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

const (
	MaxURLLength = 2048
	CodeLength   = 7
)

// 56 characters: letters and digits without the look-alikes 0, O, 1, I, l, o.
const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz"

// Errors are written to be shown to the person who typed the input.
var (
	ErrEmpty       = errors.New("Enter a URL first.")
	ErrTooLong     = errors.New("That URL is too long. The limit is 2,048 characters.")
	ErrInvalid     = errors.New("That doesn't look like a valid URL. Try something like https://example.com/page.")
	ErrScheme      = errors.New("Only http:// and https:// links are supported.")
	ErrCredentials = errors.New("URLs that contain a username or password aren't allowed.")
	ErrPrivate     = errors.New("Links to local or private network addresses aren't allowed.")
	ErrAlias       = errors.New("Use 3 to 32 letters, numbers, hyphens or underscores, starting and ending with a letter or number.")
	ErrReserved    = errors.New("That ending is reserved. Please choose another.")
)

var (
	schemeRe   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	hostPortRe = regexp.MustCompile(`^[^:/?#]+\.[^:/?#]+:\d{1,5}([/?#]|$)`)
	hostRe     = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	numericRe  = regexp.MustCompile(`^(\d+|0x[0-9a-f]*)$`)
	aliasRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,30}[a-z0-9]$`)
)

var reserved = map[string]bool{
	"api": true, "static": true, "dashboard": true, "signin": true, "sign-in": true, "login": true,
	"logout": true, "signup": true, "shorten": true, "redirect": true, "healthz": true, "admin": true,
	"account": true, "settings": true, "about": true, "help": true, "support": true, "terms": true,
	"privacy": true, "security": true, "abuse": true, "robots": true, "favicon": true, "www": true,
}

// NormalizeURL validates a destination and returns it in a consistent form.
// https:// is assumed when no scheme is given.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return "", ErrEmpty
	case len(raw) > MaxURLLength:
		return "", ErrTooLong
	case strings.Contains(raw, `\`) || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || r == unicode.ReplacementChar || unicode.Is(unicode.Cf, r)
	}):
		return "", ErrInvalid
	}
	if !schemeRe.MatchString(raw) || hostPortRe.MatchString(raw) {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrInvalid
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", ErrScheme
	}
	if u.User != nil {
		return "", ErrCredentials
	}
	if u.Opaque != "" || u.Host == "" {
		return "", ErrInvalid
	}
	host, err := normalizeHost(u.Hostname())
	if err != nil {
		return "", err
	}
	port := u.Port()
	if port == "" || (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		u.Host = host
	} else {
		u.Host = host + ":" + port
	}
	if u.Path == "" {
		u.Path = "/"
	}
	out := u.String()
	if len(out) > MaxURLLength {
		return "", ErrTooLong
	}
	return out, nil
}

func normalizeHost(host string) (string, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip = ip.Unmap(); !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || !isPublic(ip) {
			return "", ErrPrivate
		}
		if ip.Is6() {
			return "[" + ip.String() + "]", nil
		}
		return ip.String(), nil
	}
	host = strings.TrimSuffix(host, ".")
	host, err := idna.New(idna.MapForLookup(), idna.StrictDomainName(false)).ToASCII(host)
	if err != nil {
		return "", ErrInvalid
	}
	host = strings.ToLower(host)
	if host == "localhost" {
		return "", ErrPrivate
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".lan", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return "", ErrPrivate
		}
	}
	if len(host) > 253 || !hostRe.MatchString(host) {
		return "", ErrInvalid
	}
	// Browsers read hosts such as 127.1 or 0x7f.0.0.1 as IPv4 addresses.
	if numericRe.MatchString(host[strings.LastIndexByte(host, '.')+1:]) {
		return "", ErrInvalid
	}
	return host, nil
}

var specialRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
}

func isPublic(ip netip.Addr) bool {
	for _, p := range specialRanges {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// NormalizeAlias validates a custom ending. Aliases are stored in lower case.
func NormalizeAlias(alias string) (string, error) {
	alias = strings.ToLower(strings.TrimSpace(alias))
	if !aliasRe.MatchString(alias) {
		return "", ErrAlias
	}
	if reserved[alias] {
		return "", ErrReserved
	}
	return alias, nil
}

// NewCode returns a random code. Every character is equally likely.
func NewCode() string {
	code := make([]byte, 0, CodeLength)
	buf := make([]byte, 16)
	const limit = 256 - 256%len(alphabet) // drop bytes that would bias the modulo
	for {
		rand.Read(buf)
		for _, b := range buf {
			if int(b) < limit {
				if code = append(code, alphabet[int(b)%len(alphabet)]); len(code) == CodeLength {
					return string(code)
				}
			}
		}
	}
}
