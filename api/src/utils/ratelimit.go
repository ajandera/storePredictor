package utils

import (
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// RateLimiter is a simple in-memory fixed window limiter keyed by an arbitrary string
// (client IP, account id, ...). It is good enough for a single API instance; use a shared
// store (e.g. Redis) when running more replicas.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	count int
	reset time.Time
}

// NewRateLimiter allows at most limit events per key within window.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: window, buckets: map[string]*bucket{}, now: time.Now}
}

// Allow records an event for key and reports whether it is within the limit.
func (l *RateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok || now.After(b.reset) {
		// drop expired buckets from time to time so the map does not grow forever
		if len(l.buckets) > 10000 {
			for k, v := range l.buckets {
				if now.After(v.reset) {
					delete(l.buckets, k)
				}
			}
		}
		l.buckets[key] = &bucket{count: 1, reset: now.Add(l.window)}
		return true
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

// ClientIP returns the IP of the client. Proxy headers are only trusted when
// TRUST_PROXY=true (the API runs behind a reverse proxy that sets them), otherwise
// anybody could spoof them to bypass limits.
func ClientIP(r *http.Request) string {
	if os.Getenv("TRUST_PROXY") == "true" {
		if ip := strings.TrimSpace(r.Header.Get("X-Real-Ip")); ip != "" {
			return ip
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// RateLimitByIP wraps handler and answers 429 when the client IP exceeds the limiter.
// CORS preflight requests are not counted.
func RateLimitByIP(l *RateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodOptions && !l.Allow(ClientIP(r)) {
			SetupCORS(&w, r)
			w.Header().Set("Retry-After", "60")
			WriteJSONError(w, http.StatusTooManyRequests, "Too many requests, try again later")
			return
		}
		next(w, r)
	}
}
