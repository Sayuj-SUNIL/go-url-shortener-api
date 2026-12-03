package middleware

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type clientBucket struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

type RateLimiter struct {
	mu          sync.Mutex
	clients     map[string]*clientBucket
	capacity    float64
	refillRate  float64
	lastCleanup time.Time
}

func NewRateLimiter(capacity int, refillRate float64) *RateLimiter {
	return &RateLimiter{
		clients:    make(map[string]*clientBucket),
		capacity:   float64(capacity),
		refillRate: refillRate,
	}
}

func (rl *RateLimiter) Allow(clientIP string) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Periodically remove inactive clients.
	if now.Sub(rl.lastCleanup) >= time.Minute {
		for ip, bucket := range rl.clients {
			if now.Sub(bucket.lastSeen) > 2*time.Minute {
				delete(rl.clients, ip)
			}
		}
		rl.lastCleanup = now
	}

	bucket, exists := rl.clients[clientIP]

	if !exists {
		bucket = &clientBucket{
			tokens:     rl.capacity,
			lastRefill: now,
			lastSeen:   now,
		}
		rl.clients[clientIP] = bucket
	}

	// Refill tokens based on elapsed time.
	elapsed := now.Sub(bucket.lastRefill).Seconds()

	bucket.tokens = math.Min(
		rl.capacity,
		bucket.tokens+elapsed*rl.refillRate,
	)

	bucket.lastRefill = now
	bucket.lastSeen = now

	// Reject request if no tokens are available.
	if bucket.tokens < 1 {
		retryAfter := int(math.Ceil(
			(1 - bucket.tokens) / rl.refillRate,
		))

		if retryAfter < 1 {
			retryAfter = 1
		}

		return false, retryAfter
	}

	// Consume one token.
	bucket.tokens--

	return true, 0
}

func getClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return rateLimitMiddleware(next, func(_ *http.Request, ip string) (bool, int) {
		return rl.Allow(ip)
	})
}

// rateLimitMiddleware is shared by the in-memory and Redis limiters.
func rateLimitMiddleware(
	next http.Handler,
	allow func(r *http.Request, clientIP string) (bool, int),
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		clientIP := getClientIP(r)

		allowed, retryAfter := allow(r, clientIP)

		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)

			fmt.Fprintln(w, "Rate limit exceeded. Please try again later.")
			return
		}

		next.ServeHTTP(w, r)
	})
}
