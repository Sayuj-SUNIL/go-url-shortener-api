package urlshortener

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

var ErrShortCodeConflict = errors.New("short code already exists")

var ErrURLNotFound = errors.New("URL not found")

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db: db,
	}
}

// CreateShortURL inserts a new URL mapping into PostgreSQL.
func (r *Repository) CreateShortURL(
	ctx context.Context,
	shortURL ShortURL,
) (ShortURL, error) {

	query := `
        INSERT INTO short_urls (
            short_code,
            original_url,
            expires_at
        )
        VALUES ($1, $2, $3)
        RETURNING
            id,
            created_at,
            expires_at,
            click_count,
            is_active
    `

	var createdAt sql.NullTime
	var expiresAt sql.NullTime

	err := r.db.QueryRowContext(
		ctx,
		query,
		shortURL.ShortCode,
		shortURL.OriginalURL,
		shortURL.ExpiresAt,
	).Scan(
		&shortURL.ID,
		&createdAt,
		&expiresAt,
		&shortURL.ClickCount,
		&shortURL.IsActive,
	)

	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ShortURL{}, ErrShortCodeConflict
		}

		return ShortURL{}, fmt.Errorf("create short URL: %w", err)
	}

	if createdAt.Valid {
		shortURL.CreatedAt = createdAt.Time
	}

	if expiresAt.Valid {
		shortURL.ExpiresAt = &expiresAt.Time
	}

	return shortURL, nil
}

// GetOriginalURL retrieves the original URL using its short code.
func (r *Repository) GetOriginalURL(
	ctx context.Context,
	shortCode string,
) (string, error) {

	query := `
        SELECT original_url
        FROM short_urls
        WHERE short_code = $1
        AND is_active = TRUE
        AND (expires_at IS NULL OR expires_at > NOW())
    `

	var originalURL string

	err := r.db.QueryRowContext(
		ctx,
		query,
		shortCode,
	).Scan(&originalURL)

	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrURLNotFound
	}

	if err != nil {
		return "", fmt.Errorf("get original URL: %w", err)
	}

	return originalURL, nil
}

func (r *Repository) GetOriginalURLAndTrackClick(
	ctx context.Context,
	shortCode string,
) (string, error) {
	query := `
		UPDATE short_urls
		SET click_count = click_count + 1
		WHERE short_code = $1
		  AND is_active = TRUE
		  AND (expires_at IS NULL OR expires_at > NOW())
		RETURNING original_url
	`

	var originalURL string

	err := r.db.QueryRowContext(ctx, query, shortCode).Scan(&originalURL)

	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrURLNotFound
	}

	if err != nil {
		return "", fmt.Errorf("track URL click: %w", err)
	}

	return originalURL, nil
}
