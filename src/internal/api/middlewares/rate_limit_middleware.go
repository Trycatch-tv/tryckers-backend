package middlewares

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// SlidingWindowRateLimiter enforces per-key request limits within a rolling time window.
type SlidingWindowRateLimiter struct {
	mu      sync.Mutex
	maxReqs int
	window  time.Duration
	hits    map[string][]time.Time
	nowFunc func() time.Time
}

func NewSlidingWindowRateLimiter(maxReqs int, window time.Duration) *SlidingWindowRateLimiter {
	return &SlidingWindowRateLimiter{
		maxReqs: maxReqs,
		window:  window,
		hits:    make(map[string][]time.Time),
		nowFunc: time.Now,
	}
}

func (l *SlidingWindowRateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.nowFunc()
	cutoff := now.Add(-l.window)

	existing := l.hits[key]
	pruned := existing[:0]
	for _, ts := range existing {
		if ts.After(cutoff) {
			pruned = append(pruned, ts)
		}
	}

	if len(pruned) >= l.maxReqs {
		l.hits[key] = pruned
		return false
	}

	l.hits[key] = append(pruned, now)
	return true
}

// RateLimitMiddleware limits requests per client IP to protect sensitive public auth endpoints.
func RateLimitMiddleware(limiter *SlidingWindowRateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil {
			c.Next()
			return
		}
		if !limiter.Allow(c.ClientIP()) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "Demasiadas solicitudes. Por favor, intenta nuevamente en unos minutos.",
				"code":  http.StatusTooManyRequests,
			})
			return
		}
		c.Next()
	}
}
