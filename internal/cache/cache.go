package cache

import (
	"context"
	"time"
)

// CachedLink is the compact JSON payload stored in the redirect read cache.
type CachedLink struct {
	OriginalURL string     `json:"original_url"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// Stats exposes runtime cache observability counters.
type Stats struct {
	Driver  string  `json:"driver"`
	Hits    int64   `json:"hits"`
	Misses  int64   `json:"misses"`
	HitRate float64 `json:"hit_rate"`
}

// Cache abstracts the redirect lookup cache (Redis in production, in-memory locally/tests).
type Cache interface {
	DriverName() string
	Get(ctx context.Context, code string) (CachedLink, bool, error)
	Set(ctx context.Context, code string, entry CachedLink, ttl time.Duration) error
	Delete(ctx context.Context, code string) error
	Ping(ctx context.Context) error
	Stats() Stats
	Close() error
}

func hitRate(hits, misses int64) float64 {
	total := hits + misses
	if total == 0 {
		return 0
	}
	return float64(hits) * 100 / float64(total)
}
