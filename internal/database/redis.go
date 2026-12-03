package database

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

// ConnectRedis returns a Redis client configured from the environment.
//
// Redis is an optional dependency: if REDIS_ADDR is unset it returns
// (nil, nil) and the application runs on Postgres alone. If Redis is
// configured but unreachable, the client is still returned together with
// the ping error, so it can reconnect automatically once Redis comes back.
func ConnectRedis() (*redis.Client, error) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		return nil, nil
	}

	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: os.Getenv("REDIS_PASSWORD"),

		// Keep timeouts short: Redis is a fast path, and when it is slow or
		// down we would rather fall back to Postgres than stall requests.
		DialTimeout:  1 * time.Second,
		ReadTimeout:  250 * time.Millisecond,
		WriteTimeout: 250 * time.Millisecond,
		PoolSize:     25,

		// The defaults (5 dial attempts, 3 command retries with backoff)
		// add ~0.5s per call when Redis is down. Fail fast instead; every
		// caller has a Postgres or in-memory fallback.
		DialerRetries:   1,
		MaxRetries:      1,
		MaxRetryBackoff: 50 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return client, fmt.Errorf("pinging redis at %s: %w", addr, err)
	}

	return client, nil
}
