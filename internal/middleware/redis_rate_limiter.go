package middleware

import (
	"context"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// tokenBucketScript implements the same token bucket as RateLimiter, but
// atomically in Redis so the limit is shared by every API instance.
//
// It uses Redis server time rather than each instance's clock, so clock
// skew between instances cannot grant extra tokens.
//
// KEYS[1] = bucket key, ARGV[1] = capacity, ARGV[2] = refill rate (tokens/s)
// Returns {allowed (0|1), retryAfterSeconds}.
var tokenBucketScript = redis.NewScript(`
local capacity = tonumber(ARGV[1])
local rate     = tonumber(ARGV[2])

local t   = redis.call('TIME')
local now = tonumber(t[1]) + tonumber(t[2]) / 1000000

local state  = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(state[1]) or capacity
local ts     = tonumber(state[2]) or now

tokens = math.min(capacity, tokens + math.max(0, now - ts) * rate)

local allowed = 0
local retry   = 0
if tokens >= 1 then
  tokens  = tokens - 1
  allowed = 1
else
  retry = math.max(1, math.ceil((1 - tokens) / rate))
end

redis.call('HSET', KEYS[1], 'tokens', tokens, 'ts', now)
-- Expire idle buckets once they would be full again anyway.
redis.call('EXPIRE', KEYS[1], math.ceil(capacity / rate) + 1)

return {allowed, retry}
`)

// RedisRateLimiter enforces a per-IP limit shared across all instances.
// If Redis is unreachable it falls back to a per-instance in-memory limiter,
// so the API keeps working (with per-instance limits) during an outage.
type RedisRateLimiter struct {
	rdb        *redis.Client
	capacity   int
	refillRate float64
	fallback   *RateLimiter

	// degraded is true while Redis is failing; used to log transitions once
	// instead of on every request.
	degraded atomic.Bool
}

func NewRedisRateLimiter(
	rdb *redis.Client,
	capacity int,
	refillRate float64,
) *RedisRateLimiter {
	return &RedisRateLimiter{
		rdb:        rdb,
		capacity:   capacity,
		refillRate: refillRate,
		fallback:   NewRateLimiter(capacity, refillRate),
	}
}

func (rl *RedisRateLimiter) Allow(
	ctx context.Context,
	clientIP string,
) (bool, int) {
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()

	res, err := tokenBucketScript.Run(
		ctx,
		rl.rdb,
		[]string{"ratelimit:" + clientIP},
		rl.capacity,
		rl.refillRate,
	).Int64Slice()

	if err != nil || len(res) != 2 {
		if !rl.degraded.Swap(true) {
			log.Printf("Redis rate limiter unavailable, using in-memory fallback: %v", err)
		}
		return rl.fallback.Allow(clientIP)
	}

	if rl.degraded.Swap(false) {
		log.Println("Redis rate limiter recovered")
	}

	return res[0] == 1, int(res[1])
}

func (rl *RedisRateLimiter) Middleware(next http.Handler) http.Handler {
	return rateLimitMiddleware(next, func(r *http.Request, ip string) (bool, int) {
		return rl.Allow(r.Context(), ip)
	})
}
