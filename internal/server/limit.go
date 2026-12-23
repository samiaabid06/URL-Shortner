package server

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// limiter counts requests per client in fixed windows. It lives in memory, so
// each server instance counts separately.
type limiter struct {
	mu      sync.Mutex
	windows map[string]*window
	swept   time.Time
}

type window struct {
	count int
	reset time.Time
}

func newLimiter() *limiter { return &limiter{windows: map[string]*window{}, swept: time.Now()} }

// allow records a request and returns how long to wait if it is over the limit.
func (l *limiter) allow(key string, max int, per time.Duration) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.swept) > time.Minute {
		for k, w := range l.windows {
			if now.After(w.reset) {
				delete(l.windows, k)
			}
		}
		l.swept = now
	}
	w := l.windows[key]
	if w == nil || now.After(w.reset) {
		w = &window{reset: now.Add(per)}
		l.windows[key] = w
	}
	w.count++
	return w.reset.Sub(now), w.count <= max
}

func (s *Server) limited(name string, max int, per time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if wait, ok := s.limits.allow(name+"|"+s.clientKey(r), max, per); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			s.fail(w, http.StatusTooManyRequests, "You're going a little fast. Please wait a moment and try again.")
			return
		}
		next(w, r)
	}
}

// clientKey identifies the caller by address. Forwarding headers are only
// believed when the configuration says a proxy sets them.
func (s *Server) clientKey(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	switch s.cfg.ClientIP {
	case "vercel": // Vercel overwrites this header with the real client address
		host = r.Header.Get("X-Real-IP")
	case "forwarded":
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		host = strings.TrimSpace(hops[len(hops)-1])
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	if ip = ip.Unmap(); ip.Is6() { // one subscriber usually holds a whole /64
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}
