package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/makiuchi-d/gozxing"
	zxing "github.com/makiuchi-d/gozxing/qrcode"

	"github.com/samiaabid06/URL-Shortner/internal/config"
	"github.com/samiaabid06/URL-Shortner/internal/store"
)

// inbox is a mail.Sender that keeps the last code per address.
type inbox struct {
	mu    sync.Mutex
	codes map[string]string
}

func (i *inbox) SendCode(_ context.Context, to, code string, _ time.Duration) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.codes[to] = code
	return nil
}

func (i *inbox) code(email string) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.codes[email]
}

type app struct {
	*httptest.Server
	mail *inbox
	srv  *store.Store
	dsn  string
}

// newApp runs the full server on SQLite, or on PostgreSQL when
// TEST_DATABASE_URL points to an empty, disposable database.
func newApp(t *testing.T, configure ...func(*config.Config)) *app {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = filepath.Join(t.TempDir(), "test.db")
	}
	st, err := store.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	a := &app{mail: &inbox{codes: map[string]string{}}, srv: st, dsn: dsn}
	ts := httptest.NewUnstartedServer(nil)
	base, _ := url.Parse("http://" + ts.Listener.Addr().String())
	cfg := config.Config{BaseURL: base, Secret: []byte(strings.Repeat("k", 32)), ClientIP: "remote"}
	for _, f := range configure {
		f(&cfg)
	}
	site := fstest.MapFS{
		"index.html": {Data: []byte("home")}, "404.html": {Data: []byte("lost page")},
		"dashboard.html": {Data: []byte("dash")}, "signin.html": {Data: []byte("sign in")},
		"static/css/app.css": {Data: []byte("a{}")},
	}
	h, err := New(cfg, st, a.mail, site, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = h
	ts.Start()
	t.Cleanup(ts.Close)
	a.Server = ts
	return a
}

type client struct {
	t *testing.T
	a *app
	c *http.Client
}

func (a *app) client(t *testing.T) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t, a, &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *client) do(method, path string, body any, headers ...string) (*http.Response, map[string]any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.a.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	res.Body = io.NopCloser(bytes.NewReader(raw))
	var out map[string]any
	json.Unmarshal(raw, &out)
	return res, out
}

func (c *client) want(status int, method, path string, body any, headers ...string) map[string]any {
	c.t.Helper()
	res, out := c.do(method, path, body, headers...)
	if res.StatusCode != status {
		c.t.Fatalf("%s %s = %d %v, want %d", method, path, res.StatusCode, out, status)
	}
	return out
}

type obj = map[string]any

// unique keeps tests independent when they share a PostgreSQL database.
func unique(prefix string) string { return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano()) }

func (c *client) signIn(email string) {
	c.t.Helper()
	ch := c.want(200, "POST", "/api/auth/email", obj{"email": email})
	c.want(200, "POST", "/api/auth/verify", obj{"challenge_id": ch["challenge_id"], "code": c.a.mail.code(email)})
}

func pathOf(t *testing.T, short any) string {
	u, err := url.Parse(short.(string))
	if err != nil {
		t.Fatal(err)
	}
	return u.Path
}

func TestShortenAndRedirect(t *testing.T) {
	a := newApp(t)
	c := a.client(t)
	dest := "https://example.com/" + unique("page") + "?a=1&b=%20#top"
	link := c.want(201, "POST", "/api/shorten", obj{"url": dest})
	if link["original_url"] != dest || !strings.HasPrefix(link["short_url"].(string), a.URL+"/") {
		t.Fatalf("unexpected link: %v", link)
	}
	for _, p := range []string{pathOf(t, link["short_url"]), "/redirect/" + link["code"].(string)} {
		res, _ := c.do("GET", p, nil)
		if res.StatusCode != 302 || res.Header.Get("Location") != dest || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("GET %s = %d to %q (%v)", p, res.StatusCode, res.Header.Get("Location"), res.Header)
		}
	}
	// The same URL again gives the same link; another URL gives another.
	if again := c.want(200, "POST", "/api/shorten", obj{"url": dest}); again["code"] != link["code"] {
		t.Errorf("duplicate got a new code: %v", again)
	}
	if other := c.want(201, "POST", "/api/shorten", obj{"url": dest + "x"}); other["code"] == link["code"] {
		t.Error("different URL reused a code")
	}
	c.want(200, "POST", "/shorten", obj{"url": dest}) // path from the first version
}

func TestShortenRejectsBadInput(t *testing.T) {
	a := newApp(t)
	c := a.client(t)
	for _, u := range []string{"", "nope", "javascript:alert(1)", "http://127.0.0.1/", "https://a@b.com/", a.URL + "/abc"} {
		if out := c.want(422, "POST", "/api/shorten", obj{"url": u}); out["error"] == "" {
			t.Errorf("%q: no message", u)
		}
	}
	c.want(415, "POST", "/api/shorten", nil)
	c.want(400, "POST", "/api/shorten", "not an object")
	c.want(413, "POST", "/api/shorten", obj{"url": strings.Repeat("a", 20<<10)})
	c.want(401, "POST", "/api/shorten", obj{"url": "https://example.com", "alias": "my-alias"})
}

func TestUnknownPathsAre404(t *testing.T) {
	c := newApp(t).client(t)
	for _, p := range []string{"/NoSuch1", "/a/b/c", "/static/none.css"} {
		res, _ := c.do("GET", p, nil)
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 404 || string(body) != "lost page" {
			t.Errorf("GET %s = %d %q", p, res.StatusCode, body)
		}
	}
	c.want(404, "GET", "/api/none", nil)
}

func TestQRCodeScans(t *testing.T) {
	a := newApp(t)
	c := a.client(t)
	link := c.want(201, "POST", "/api/shorten", obj{"url": "https://example.com/" + unique("qr")})
	for in, want := range map[string]string{
		"example.com/menu":         "https://example.com/menu",
		link["short_url"].(string): link["short_url"].(string),
	} {
		res, _ := c.do("POST", "/api/qr", obj{"url": in, "size": 512})
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
			t.Fatalf("%q: %d %v", in, res.StatusCode, res.Header)
		}
		img, err := png.Decode(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		bmp, _ := gozxing.NewBinaryBitmapFromImage(img)
		got, err := zxing.NewQRCodeReader().Decode(bmp, nil)
		if err != nil || got.GetText() != want || res.Header.Get("X-QR-Content") != want {
			t.Errorf("scanned %v (%v), want %q", got, err, want)
		}
	}
	c.want(422, "POST", "/api/qr", obj{"url": "javascript:alert(1)"})
	c.want(422, "POST", "/api/qr", obj{"url": "https://example.com", "size": 50_000})
}

func TestSignInFlow(t *testing.T) {
	a := newApp(t)
	c, email := a.client(t), unique("ada")+"@example.com"

	if res, _ := c.do("GET", "/dashboard", nil); res.StatusCode != 303 || res.Header.Get("Location") != "/signin" {
		t.Errorf("signed-out dashboard = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	ch := c.want(200, "POST", "/api/auth/email", obj{"email": "  " + strings.ToUpper(email)})
	code := a.mail.code(email)
	if strings.Contains(fmt.Sprint(ch), code) {
		t.Fatal("the response leaks the code")
	}
	good := obj{"challenge_id": ch["challenge_id"], "code": code}
	c.want(401, "POST", "/api/auth/verify", obj{"challenge_id": ch["challenge_id"], "code": "x"})
	c.want(401, "POST", "/api/auth/verify", obj{"challenge_id": "other", "code": code})
	c.want(200, "POST", "/api/auth/verify", good)
	if me := c.want(200, "GET", "/api/me", nil); me["signed_in"] != true || me["email"] != email {
		t.Errorf("me = %v", me)
	}
	a.client(t).want(401, "POST", "/api/auth/verify", good) // single use

	u, _ := url.Parse(a.URL)
	old := c.c.Jar.Cookies(u)
	c.want(200, "GET", "/dashboard", nil)
	c.want(204, "POST", "/api/auth/logout", nil)
	c.c.Jar.SetCookies(u, old)
	c.want(401, "GET", "/api/links", nil) // the old cookie is dead on the server too

	for _, bad := range []string{"", "ada", "a@b", "Ada <ada@example.com>", "a@example.com\r\nBcc: x@example.com"} {
		c.want(422, "POST", "/api/auth/email", obj{"email": bad})
	}
}

func TestCodeLimits(t *testing.T) {
	a := newApp(t)
	c, email := a.client(t), unique("bob")+"@example.com"
	ch := c.want(200, "POST", "/api/auth/email", obj{"email": email})
	for range codeMaxAttempts {
		c.want(401, "POST", "/api/auth/verify", obj{"challenge_id": ch["challenge_id"], "code": "wrong"})
	}
	c.want(401, "POST", "/api/auth/verify", obj{"challenge_id": ch["challenge_id"], "code": a.mail.code(email)})
	for range codesPerHour - 1 {
		c.want(200, "POST", "/api/auth/email", obj{"email": email})
	}
	c.want(429, "POST", "/api/auth/email", obj{"email": email})

	// Expired codes are refused even when correct.
	expired := store.Challenge{ID: unique("c"), Email: email, CodeHash: "h", ExpiresAt: time.Now().Add(-time.Second)}
	if err := a.srv.CreateChallenge(t.Context(), expired); err != nil {
		t.Fatal(err)
	}
	if _, err := a.srv.AttemptChallenge(t.Context(), expired.ID, 5); err != store.ErrNotFound {
		t.Errorf("expired challenge: %v", err)
	}
}

func TestLinksBelongToTheirOwner(t *testing.T) {
	a := newApp(t)
	ada, bob := a.client(t), a.client(t)
	ada.signIn(unique("ada") + "@example.com")
	bob.signIn(unique("bob") + "@example.com")
	alias := unique("Sale-")

	link := ada.want(201, "POST", "/api/shorten", obj{"url": "https://example.com/100%25_off", "alias": alias})
	if link["code"] != strings.ToLower(alias) {
		t.Errorf("code = %v", link["code"])
	}
	bob.want(409, "POST", "/api/shorten", obj{"url": "https://example.com/", "alias": strings.ToUpper(alias)})
	bob.want(422, "POST", "/api/shorten", obj{"url": "https://example.com/", "alias": "dashboard"})
	ada.want(201, "POST", "/api/shorten", obj{"url": "https://example.org/other"})

	// Only real visits count, whatever the case of the alias.
	ada.want(302, "GET", "/"+alias, nil)
	ada.want(302, "GET", "/"+strings.ToLower(alias), nil)
	ada.want(302, "HEAD", "/"+alias, nil)
	ada.want(302, "GET", "/"+alias, nil, "Sec-Purpose", "prefetch")

	list := ada.want(200, "GET", "/api/links?q=EXAMPLE.com", nil)
	if list["total"] != 1.0 || list["links"].([]any)[0].(obj)["clicks"] != 2.0 {
		t.Errorf("list = %v", list)
	}
	if l := ada.want(200, "GET", "/api/links?q=%25_", nil); l["total"] != 0.0 { // stored as "%25_": no literal "%_"
		t.Errorf("wildcards were not escaped: %v", l)
	}
	if l := ada.want(200, "GET", "/api/links?limit=1&offset=1", nil); l["total"] != 2.0 || len(l["links"].([]any)) != 1 {
		t.Errorf("page = %v", l)
	}
	if l := bob.want(200, "GET", "/api/links", nil); l["total"] != 0.0 {
		t.Errorf("bob sees %v", l)
	}

	id := "/api/links/" + link["id"].(string)
	a.client(t).want(401, "DELETE", id, nil)
	bob.want(404, "DELETE", id, nil)
	ada.want(302, "GET", "/"+alias, nil)
	ada.want(204, "DELETE", id, nil)
	ada.want(404, "DELETE", id, nil)
	ada.want(404, "GET", "/"+alias, nil)
	bob.want(409, "POST", "/api/shorten", obj{"url": "https://example.com/", "alias": alias}) // stays reserved
}

func TestConcurrentClicksAreAllCounted(t *testing.T) {
	a := newApp(t)
	c := a.client(t)
	c.signIn(unique("eve") + "@example.com")
	link := c.want(201, "POST", "/api/shorten", obj{"url": "https://example.com/"})
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() { a.client(t).do("GET", "/"+link["code"].(string), nil) })
	}
	wg.Wait()
	l := c.want(200, "GET", "/api/links", nil)["links"].([]any)[0].(obj)
	if l["clicks"] != 40.0 {
		t.Errorf("clicks = %v, want 40", l["clicks"])
	}
}

func TestCrossSiteAndCORS(t *testing.T) {
	c := newApp(t, func(cfg *config.Config) { cfg.AllowedOrigins = []string{"https://friend.example"} }).client(t)
	body := obj{"url": "https://example.com/cors"}
	c.want(403, "POST", "/api/shorten", body, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")
	c.want(403, "POST", "/api/auth/logout", nil, "Origin", "https://evil.example")
	res, _ := c.do("POST", "/api/shorten", body, "Origin", "https://friend.example", "Sec-Fetch-Site", "cross-site")
	if res.StatusCode >= 300 || res.Header.Get("Access-Control-Allow-Origin") != "https://friend.example" {
		t.Errorf("allowed origin: %d %v", res.StatusCode, res.Header)
	}
	c.want(204, "OPTIONS", "/api/shorten", nil, "Origin", "https://friend.example")
	if res, _ := c.do("GET", "/", nil); res.Header.Get("Content-Security-Policy") == "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers missing: %v", res.Header)
	}
}

func TestRateLimitIgnoresSpoofedHeaders(t *testing.T) {
	c := newApp(t).client(t)
	for i := range 30 {
		c.want(422, "POST", "/api/shorten", obj{"url": ""}, "X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i))
	}
	res, _ := c.do("POST", "/api/shorten", obj{"url": ""}, "X-Forwarded-For", "203.0.113.99")
	if res.StatusCode != 429 || res.Header.Get("Retry-After") == "" {
		t.Errorf("got %d %v", res.StatusCode, res.Header)
	}
}

func TestSecureCookie(t *testing.T) {
	a := newApp(t, func(cfg *config.Config) { cfg.BaseURL, _ = url.Parse("https://links.example") })
	c, email := a.client(t), unique("sec")+"@example.com"
	ch := c.want(200, "POST", "/api/auth/email", obj{"email": email})
	res, _ := c.do("POST", "/api/auth/verify", obj{"challenge_id": ch["challenge_id"], "code": a.mail.code(email)})
	got := res.Header.Get("Set-Cookie")
	for _, part := range []string{"__Host-session=", "HttpOnly", "Secure", "SameSite=Lax", "Path=/"} {
		if !strings.Contains(got, part) {
			t.Errorf("cookie %q lacks %s", got, part)
		}
	}
}

func TestDataSurvivesReopen(t *testing.T) {
	a := newApp(t)
	link := a.client(t).want(201, "POST", "/api/shorten", obj{"url": "https://example.com/" + unique("keep")})
	a.srv.Close()
	st, err := store.Open(t.Context(), a.dsn) // also proves that migrating twice is harmless
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if dest, err := st.Destination(t.Context(), link["code"].(string), false); err != nil || dest != link["original_url"] {
		t.Errorf("after reopen: %q, %v", dest, err)
	}
}
