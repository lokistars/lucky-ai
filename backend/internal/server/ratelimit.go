package server

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   []time.Time
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window}
}

func (l *rateLimiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-l.window)
	drop := 0
	for drop < len(l.hits) && l.hits[drop].Before(cutoff) {
		drop++
	}
	if drop > 0 {
		l.hits = append(l.hits[:0], l.hits[drop:]...)
	}

	if len(l.hits) >= l.max {
		return false
	}
	l.hits = append(l.hits, now)
	return true
}

func (l *rateLimiter) retryAfter(now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) == 0 {
		return 0
	}
	return l.hits[0].Add(l.window).Sub(now)
}

func (s *Server) rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		if !s.limiter.allow(now) {
			secs := int(math.Ceil(s.limiter.retryAfter(now).Seconds()))
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, "rate_limit_exceeded", "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}
