
package monitoring

import (
	"context"
	"database/sql"
	"fmt"
)

type Stats struct {
	TotalURLs     int64 `json:"total_urls"`
	ActiveURLs    int64 `json:"active_urls"`
	ExpiredURLs   int64 `json:"expired_urls"`
	InactiveURLs  int64 `json:"inactive_urls"`
	TotalClicks   int64 `json:"total_clicks"`
}

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) GetStats(ctx context.Context) (Stats, error) {
	query := `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (
				WHERE is_active = TRUE
				AND (expires_at IS NULL OR expires_at > NOW())
			),
			COUNT(*) FILTER (
				WHERE expires_at IS NOT NULL
				AND expires_at <= NOW()
			),
			COUNT(*) FILTER (
				WHERE is_active = FALSE
				AND (expires_at IS NULL OR expires_at > NOW())
			),
			COALESCE(SUM(click_count), 0)
		FROM short_urls;
	`

	var stats Stats

	err := r.db.QueryRowContext(ctx, query).Scan(
		&stats.TotalURLs,
		&stats.ActiveURLs,
		&stats.ExpiredURLs,
		&stats.InactiveURLs,
		&stats.TotalClicks,
	)

	if err != nil {
		return Stats{}, fmt.Errorf("retrieve application stats: %w", err)
	}

	return stats, nil
}
