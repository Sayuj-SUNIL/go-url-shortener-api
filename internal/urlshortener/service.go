package urlshortener

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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
	repo *Repository
}

func NewService(repo *Repository) *Service {
	return &Service{
		repo: repo,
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

func (s *Service) GetOriginalURL(
	ctx context.Context,
	shortCode string,
) (string, error) {
	return s.repo.GetOriginalURL(ctx, shortCode)
}

func (s *Service) GetOriginalURLAndTrackClick(
	ctx context.Context,
	shortCode string,
) (string, error) {
	return s.repo.GetOriginalURLAndTrackClick(ctx, shortCode)
}
