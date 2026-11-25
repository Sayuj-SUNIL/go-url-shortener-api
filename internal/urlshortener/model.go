package urlshortener

import "time"

type ShortURL struct {
	ID          int64
	ShortCode   string
	OriginalURL string
	CreatedAt   time.Time
	ExpiresAt   *time.Time
	ClickCount  int64
	IsActive    bool
}
