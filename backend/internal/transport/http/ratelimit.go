package httpapi

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	authRequestsPerMinute = 30
	authRateBurst         = 30

	relatedRequestsPerMinute = 30
	relatedRateBurst         = 30
)

type rateBucket struct {
	tokens float64
	last   time.Time
}

type ipRateLimiter struct {
	mu       sync.Mutex
	rate     float64
	burst    float64
	clients  map[string]*rateBucket
	lastScan time.Time
}

func newIPRateLimiter(requestsPerMinute float64, burst int) *ipRateLimiter {
	return &ipRateLimiter{
		rate:     requestsPerMinute / 60.0,
		burst:    float64(burst),
		clients:  make(map[string]*rateBucket),
		lastScan: time.Now(),
	}
}

// allow consumes one token for key. The second return value is the number of
// seconds until the next request is allowed when the bucket is empty.
func (l *ipRateLimiter) allow(key string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.clients) > 4096 && now.Sub(l.lastScan) > 5*time.Minute {
		for client, bucket := range l.clients {
			if now.Sub(bucket.last) > 10*time.Minute {
				delete(l.clients, client)
			}
		}
		l.lastScan = now
	}

	bucket, ok := l.clients[key]
	if !ok {
		bucket = &rateBucket{tokens: l.burst, last: now}
		l.clients[key] = bucket
	}
	elapsed := now.Sub(bucket.last).Seconds()
	if elapsed > 0 {
		bucket.tokens = math.Min(l.burst, bucket.tokens+elapsed*l.rate)
		bucket.last = now
	}
	if bucket.tokens >= 1 {
		bucket.tokens -= 1
		return true, 0
	}
	waitSeconds := int(math.Ceil((1 - bucket.tokens) / l.rate))
	if waitSeconds < 1 {
		waitSeconds = 1
	}
	return false, waitSeconds
}

func (a *api) authRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.authLimiter != nil {
			allowed, retryAfter := a.authLimiter.allow(clientAddress(r), time.Now())
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many authentication requests")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	remoteIP := net.ParseIP(host)
	// The production API is bound to loopback behind a trusted Nginx proxy that
	// overwrites X-Real-IP. Never honor that header for non-loopback peers.
	if remoteIP != nil && remoteIP.IsLoopback() {
		if realIP := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); realIP != nil {
			return realIP.String()
		}
	}
	if remoteIP != nil {
		return remoteIP.String()
	}
	return host
}
