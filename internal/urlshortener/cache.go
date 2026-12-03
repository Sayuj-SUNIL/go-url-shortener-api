package urlshortener

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// urlCacheMaxTTL caps how long a short_code -> URL mapping is cached.
	// It bounds staleness if a row is deactivated directly in the database.
	urlCacheMaxTTL = 30 * time.Minute

	urlKeyPrefix = "url:"

	// pendingClicksKey is a Redis hash of short_code -> clicks not yet
	// written to Postgres.
	pendingClicksKey = "clicks:pending"
)

// errCacheMiss means Redis is reachable but does not hold the key.
var errCacheMiss = errors.New("cache miss")

// Cache stores short_code -> original_url mappings and buffers click counts
// in Redis. Every method returns an error rather than panicking when Redis
// is unavailable, so callers can fall back to Postgres.
type Cache struct {
	rdb *redis.Client
}

func NewCache(rdb *redis.Client) *Cache {
	return &Cache{rdb: rdb}
}

// GetURL returns the cached original URL, errCacheMiss if not cached, or
// another error if Redis is unavailable.
func (c *Cache) GetURL(ctx context.Context, shortCode string) (string, error) {
	url, err := c.rdb.Get(ctx, urlKeyPrefix+shortCode).Result()
	if errors.Is(err, redis.Nil) {
		return "", errCacheMiss
	}
	return url, err
}

// SetURL caches a mapping. The TTL never extends past expiresAt, so an
// expiring link stops resolving on time even when served from cache.
func (c *Cache) SetURL(
	ctx context.Context,
	shortCode, originalURL string,
	expiresAt *time.Time,
) error {
	ttl := urlCacheMaxTTL
	if expiresAt != nil {
		untilExpiry := time.Until(*expiresAt)
		if untilExpiry <= 0 {
			return nil
		}
		ttl = min(ttl, untilExpiry)
	}

	return c.rdb.Set(ctx, urlKeyPrefix+shortCode, originalURL, ttl).Err()
}

// IncrClick buffers one click for later flushing to Postgres.
func (c *Cache) IncrClick(ctx context.Context, shortCode string) error {
	return c.rdb.HIncrBy(ctx, pendingClicksKey, shortCode, 1).Err()
}

// takePendingClicks atomically reads and clears the click buffer, so with
// several API instances each buffered click is flushed exactly once.
func (c *Cache) takePendingClicks(ctx context.Context) (map[string]int64, error) {
	var getAll *redis.MapStringStringCmd

	_, err := c.rdb.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		getAll = pipe.HGetAll(ctx, pendingClicksKey)
		pipe.Del(ctx, pendingClicksKey)
		return nil
	})
	if err != nil {
		return nil, err
	}

	clicks := make(map[string]int64, len(getAll.Val()))
	for code, raw := range getAll.Val() {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			continue
		}
		clicks[code] = n
	}

	return clicks, nil
}

// restorePendingClicks puts clicks back into the buffer after a failed
// Postgres write so they are retried on the next flush.
func (c *Cache) restorePendingClicks(
	ctx context.Context,
	clicks map[string]int64,
) error {
	_, err := c.rdb.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		for code, n := range clicks {
			pipe.HIncrBy(ctx, pendingClicksKey, code, n)
		}
		return nil
	})
	return err
}

// ClickFlusher periodically moves buffered click counts from Redis into
// Postgres.
type ClickFlusher struct {
	cache    *Cache
	repo     *Repository
	interval time.Duration
}

func NewClickFlusher(
	cache *Cache,
	repo *Repository,
	interval time.Duration,
) *ClickFlusher {
	return &ClickFlusher{cache: cache, repo: repo, interval: interval}
}

// Run flushes every interval until ctx is cancelled, then performs one
// final flush so clicks buffered before shutdown are not lost.
func (f *ClickFlusher) Run(ctx context.Context) {
	ticker := time.NewTicker(f.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if err := f.Flush(ctx); err != nil {
				log.Printf("Click flush failed: %v", err)
			}

		case <-ctx.Done():
			finalCtx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			if err := f.Flush(finalCtx); err != nil {
				log.Printf("Final click flush failed: %v", err)
			}
			cancel()
			return
		}
	}
}

// Flush writes all currently buffered clicks to Postgres.
func (f *ClickFlusher) Flush(ctx context.Context) error {
	clicks, err := f.cache.takePendingClicks(ctx)
	if err != nil {
		return fmt.Errorf("read click buffer: %w", err)
	}
	if len(clicks) == 0 {
		return nil
	}

	dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := f.repo.AddClicks(dbCtx, clicks); err != nil {
		// Use a fresh context: ctx may be the one that just timed out.
		restoreCtx, cancelRestore := context.WithTimeout(
			context.Background(),
			2*time.Second,
		)
		defer cancelRestore()

		if restoreErr := f.cache.restorePendingClicks(restoreCtx, clicks); restoreErr != nil {
			return fmt.Errorf(
				"write clicks: %w; restore to redis also failed, %d codes lost: %v",
				err, len(clicks), restoreErr,
			)
		}
		return fmt.Errorf("write clicks (will retry): %w", err)
	}

	return nil
}
