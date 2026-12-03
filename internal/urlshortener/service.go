package urlshortener

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"time"
)

var (
	ErrInvalidURL           = errors.New("invalid URL")
	ErrCodeGeneration       = errors.New("could not generate short code")
	ErrCodeRetriesExhausted = errors.New("could not generate a unique short code")
)

const (
	shortCodeLength   = 8
	maxCreateAttempts = 5
)

type Service struct {
	repo  *Repository
	cache *Cache // nil when Redis is not configured
}

// NewService creates the URL service. cache may be nil, in which case every
// lookup goes straight to Postgres.
func NewService(repo *Repository, cache *Cache) *Service {
	return &Service{
		repo:  repo,
		cache: cache,
	}
}

func (s *Service) CreateShortURL(
	ctx context.Context,
	originalURL string,
) (ShortURL, error) {

	// 1. Validate the submitted URL.
	parsedURL, err := url.ParseRequestURI(originalURL)
	if err != nil ||
		parsedURL.Host == "" ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return ShortURL{}, ErrInvalidURL
	}

	// 2. Generate a short code and save it.
	for attempt := 0; attempt < maxCreateAttempts; attempt++ {
		code, err := GenerateShortCode(shortCodeLength)
		if err != nil {
			return ShortURL{}, fmt.Errorf("%w: %v", ErrCodeGeneration, err)
		}

		shortURL := ShortURL{
			ShortCode:   code,
			OriginalURL: originalURL,
		}

		createdURL, err := s.repo.CreateShortURL(ctx, shortURL)
		if err == nil {
			s.warmCache(ctx, createdURL)
			return createdURL, nil
		}

		// A collision is expected to be rare.
		// Retry only when the database reports a duplicate code.
		if errors.Is(err, ErrShortCodeConflict) {
			continue
		}

		return ShortURL{}, err
	}

	return ShortURL{}, ErrCodeRetriesExhausted
}

// warmCache caches a newly created link, since new links are often visited
// right away. Failure is harmless: the first redirect will populate it.
func (s *Service) warmCache(ctx context.Context, u ShortURL) {
	if s.cache == nil {
		return
	}

	if err := s.cache.SetURL(ctx, u.ShortCode, u.OriginalURL, u.ExpiresAt); err != nil {
		log.Printf("Cache warm failed for %q: %v", u.ShortCode, err)
	}
}

// GetOriginalURL resolves a short code without counting a click
// (used for HEAD requests).
func (s *Service) GetOriginalURL(
	ctx context.Context,
	shortCode string,
) (string, error) {
	return s.resolve(ctx, shortCode, false)
}

// GetOriginalURLAndTrackClick resolves a short code and counts one click.
func (s *Service) GetOriginalURLAndTrackClick(
	ctx context.Context,
	shortCode string,
) (string, error) {
	return s.resolve(ctx, shortCode, true)
}

func (s *Service) resolve(
	ctx context.Context,
	shortCode string,
	trackClick bool,
) (string, error) {
	if s.cache == nil {
		return s.resolveFromDB(ctx, shortCode, trackClick)
	}

	originalURL, err := s.cache.GetURL(ctx, shortCode)

	switch {
	case err == nil:
		// Cache hit: no Postgres round trip.

	case errors.Is(err, errCacheMiss):
		var expiresAt *time.Time

		originalURL, expiresAt, err = s.repo.GetActiveURL(ctx, shortCode)
		if err != nil {
			return "", err
		}

		if err := s.cache.SetURL(ctx, shortCode, originalURL, expiresAt); err != nil {
			log.Printf("Cache set failed for %q: %v", shortCode, err)
		}

	default:
		// Redis is unavailable: behave exactly as without a cache.
		return s.resolveFromDB(ctx, shortCode, trackClick)
	}

	if trackClick {
		s.trackClick(ctx, shortCode)
	}

	return originalURL, nil
}

func (s *Service) resolveFromDB(
	ctx context.Context,
	shortCode string,
	trackClick bool,
) (string, error) {
	if trackClick {
		return s.repo.GetOriginalURLAndTrackClick(ctx, shortCode)
	}
	return s.repo.GetOriginalURL(ctx, shortCode)
}

// trackClick buffers the click in Redis, falling back to a direct Postgres
// update. The redirect still succeeds if both fail; only the count is lost.
func (s *Service) trackClick(ctx context.Context, shortCode string) {
	if err := s.cache.IncrClick(ctx, shortCode); err == nil {
		return
	}

	if err := s.repo.AddClicks(ctx, map[string]int64{shortCode: 1}); err != nil {
		log.Printf("Could not record click for %q: %v", shortCode, err)
	}
}
