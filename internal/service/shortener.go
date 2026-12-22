package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/analytics"
	"github.com/christoffer1009/url-shortener-go/internal/cache"
	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/christoffer1009/url-shortener-go/internal/store"
)

const maxCollisionRetries = 5

// MetricsSnapshot exposes live operational metrics for dashboards and /api/v1/metrics.
type MetricsSnapshot struct {
	StorageDriver  string                `json:"storage_driver"`
	Cache          cache.Stats           `json:"cache"`
	ClickWorker    analytics.WorkerStats `json:"click_worker"`
	RedirectsTotal int64                 `json:"redirects_total"`
	CreatedTotal   int64                 `json:"created_total"`
	UptimeSeconds  int64                 `json:"uptime_seconds"`
}

// ShortenerService orchestrates URL validation, unbiased Base62 generation with DB uniqueness retries,
// Redis/memory cache-aside reads, and non-blocking click analytics.
type ShortenerService struct {
	repo      store.Repository
	cache     cache.Cache
	worker    *analytics.Worker
	codegen   domain.CodeGenerator
	validator *domain.URLValidator
	logger    *slog.Logger
	baseURL   string
	cacheTTL  time.Duration
	startedAt time.Time

	redirectsTotal atomic.Int64
	createdTotal   atomic.Int64
}

// NewShortenerService constructs the application service.
func NewShortenerService(
	repo store.Repository,
	c cache.Cache,
	worker *analytics.Worker,
	codegen domain.CodeGenerator,
	validator *domain.URLValidator,
	logger *slog.Logger,
	baseURL string,
	cacheTTL time.Duration,
) *ShortenerService {
	if logger == nil {
		logger = slog.Default()
	}
	if cacheTTL <= 0 {
		cacheTTL = 15 * time.Minute
	}
	return &ShortenerService{
		repo:      repo,
		cache:     c,
		worker:    worker,
		codegen:   codegen,
		validator: validator,
		logger:    logger,
		baseURL:   strings.TrimRight(baseURL, "/"),
		cacheTTL:  cacheTTL,
		startedAt: time.Now(),
	}
}

// Create validates input, assigns a custom alias or collision-safe Base62 code, persists to DB, and warms the cache.
func (s *ShortenerService) Create(ctx context.Context, input domain.CreateLinkInput) (domain.Link, error) {
	normalizedURL, err := s.validator.ValidateURL(input.OriginalURL)
	if err != nil {
		return domain.Link{}, err
	}

	alias, err := s.validator.ValidateAlias(input.CustomAlias)
	if err != nil {
		return domain.Link{}, err
	}

	title := strings.TrimSpace(input.Title)
	if len(title) > 160 {
		title = title[:160]
	}

	now := time.Now().UTC()
	var expiresAt *time.Time
	if input.ExpiresIn != nil && *input.ExpiresIn > 0 {
		t := now.Add(*input.ExpiresIn)
		expiresAt = &t
	}

	var created domain.Link
	if alias != "" {
		created, err = s.repo.Create(ctx, domain.Link{
			Code:        alias,
			OriginalURL: normalizedURL,
			Title:       title,
			ExpiresAt:   expiresAt,
			CreatedAt:   now,
		})
		if err != nil {
			return domain.Link{}, err
		}
	} else {
		var lastErr error
		for attempt := 0; attempt < maxCollisionRetries; attempt++ {
			code, genErr := s.codegen.Generate(domain.DefaultCodeLength)
			if genErr != nil {
				return domain.Link{}, fmt.Errorf("generate short code: %w", genErr)
			}
			created, lastErr = s.repo.Create(ctx, domain.Link{
				Code:        code,
				OriginalURL: normalizedURL,
				Title:       title,
				ExpiresAt:   expiresAt,
				CreatedAt:   now,
			})
			if lastErr == nil {
				break
			}
			if !errors.Is(lastErr, domain.ErrCodeConflict) {
				return domain.Link{}, lastErr
			}
			s.logger.Warn("short code collision detected, retrying", "attempt", attempt+1, "code", code)
		}
		if lastErr != nil {
			return domain.Link{}, lastErr
		}
	}

	created.ShortURL = s.formatShortURL(created.Code)
	s.createdTotal.Add(1)
	s.warmCache(ctx, created)
	return created, nil
}

// Resolve performs a cache-aside lookup, enforces expiration, and enqueues an async click event.
func (s *ShortenerService) Resolve(ctx context.Context, code, referer, userAgent string) (string, error) {
	now := time.Now().UTC()

	if entry, hit, err := s.cache.Get(ctx, code); err != nil {
		s.logger.Warn("cache read error, falling back to database", "code", code, "error", err)
	} else if hit {
		if entry.ExpiresAt != nil && !now.Before(*entry.ExpiresAt) {
			_ = s.cache.Delete(ctx, code)
			return "", domain.ErrExpired
		}
		s.recordRedirect(code, referer, userAgent, now)
		return entry.OriginalURL, nil
	}

	link, err := s.repo.GetByCode(ctx, code)
	if err != nil {
		return "", err
	}
	if link.IsExpired(now) {
		return "", domain.ErrExpired
	}

	s.warmCache(ctx, link)
	s.recordRedirect(code, referer, userAgent, now)
	return link.OriginalURL, nil
}

// GetByCode retrieves metadata for a short link without counting a click.
func (s *ShortenerService) GetByCode(ctx context.Context, code string) (domain.Link, error) {
	link, err := s.repo.GetByCode(ctx, code)
	if err != nil {
		return domain.Link{}, err
	}
	link.ShortURL = s.formatShortURL(link.Code)
	return link, nil
}

// List returns paginated links and aggregate KPIs.
func (s *ShortenerService) List(ctx context.Context, query domain.ListLinksQuery) (domain.ListLinksResult, error) {
	res, err := s.repo.List(ctx, query)
	if err != nil {
		return domain.ListLinksResult{}, err
	}
	for i := range res.Items {
		res.Items[i].ShortURL = s.formatShortURL(res.Items[i].Code)
	}
	return res, nil
}

// GetStats returns 14-day click timeline and top referrers for a code.
func (s *ShortenerService) GetStats(ctx context.Context, code string, days int) (domain.LinkStats, error) {
	stats, err := s.repo.GetStats(ctx, code, days)
	if err != nil {
		return domain.LinkStats{}, err
	}
	stats.Link.ShortURL = s.formatShortURL(stats.Link.Code)
	return stats, nil
}

// Delete removes the link from persistent storage and evicts it from the cache.
func (s *ShortenerService) Delete(ctx context.Context, code string) error {
	if err := s.repo.Delete(ctx, code); err != nil {
		return err
	}
	if err := s.cache.Delete(ctx, code); err != nil {
		s.logger.Warn("cache eviction failed after delete", "code", code, "error", err)
	}
	return nil
}

// Ready verifies connectivity to both the primary database and cache layer.
func (s *ShortenerService) Ready(ctx context.Context) (map[string]string, error) {
	checks := map[string]string{
		"database": "ok",
		"cache":    "ok",
	}
	var firstErr error
	if err := s.repo.Ping(ctx); err != nil {
		checks["database"] = err.Error()
		firstErr = err
	}
	if err := s.cache.Ping(ctx); err != nil {
		checks["cache"] = err.Error()
		if firstErr == nil {
			firstErr = err
		}
	}
	return checks, firstErr
}

// Metrics returns a live operational snapshot.
func (s *ShortenerService) Metrics() MetricsSnapshot {
	return MetricsSnapshot{
		StorageDriver:  s.repo.DriverName(),
		Cache:          s.cache.Stats(),
		ClickWorker:    s.worker.Stats(),
		RedirectsTotal: s.redirectsTotal.Load(),
		CreatedTotal:   s.createdTotal.Load(),
		UptimeSeconds:  int64(time.Since(s.startedAt).Seconds()),
	}
}

// SeedDemoLinks populates realistic portfolio links and 14-day click telemetry when the database is empty.
func (s *ShortenerService) SeedDemoLinks(ctx context.Context) error {
	existing, err := s.repo.List(ctx, domain.ListLinksQuery{Limit: 1})
	if err != nil || existing.Total > 0 {
		return err
	}

	now := time.Now().UTC()
	inSevenDays := now.Add(7 * 24 * time.Hour)
	inOneDay := now.Add(24 * time.Hour)
	expiredYesterday := now.Add(-12 * time.Hour)

	demoLinks := []domain.Link{
		{
			Code:        "go-docs",
			OriginalURL: "https://go.dev/doc/effective_go",
			Title:       "Effective Go — Official Guide",
			CreatedAt:   now.Add(-10 * 24 * time.Hour),
		},
		{
			Code:        "pg16-rel",
			OriginalURL: "https://www.postgresql.org/docs/16/index.html",
			Title:       "PostgreSQL 16 Documentation",
			ExpiresAt:   &inSevenDays,
			CreatedAt:   now.Add(-6 * 24 * time.Hour),
		},
		{
			Code:        "redis-io",
			OriginalURL: "https://redis.io/docs/latest/develop/use/patterns/",
			Title:       "Redis Caching Patterns",
			ExpiresAt:   &inOneDay,
			CreatedAt:   now.Add(-3 * 24 * time.Hour),
		},
		{
			Code:        "k6-bench",
			OriginalURL: "https://grafana.com/docs/k6/latest/",
			Title:       "Grafana k6 Load Testing Docs",
			CreatedAt:   now.Add(-2 * 24 * time.Hour),
		},
		{
			Code:        "promo-old",
			OriginalURL: "https://github.com/christoffer1009/url-shortener-go",
			Title:       "Expired Campaign Link (Demo 410 Gone)",
			ExpiresAt:   &expiredYesterday,
			CreatedAt:   now.Add(-9 * 24 * time.Hour),
		},
	}

	for _, l := range demoLinks {
		created, err := s.repo.Create(ctx, l)
		if err != nil && !errors.Is(err, domain.ErrCodeConflict) {
			return err
		}
		if err == nil && !created.IsExpired(now) {
			s.warmCache(ctx, created)
		}
	}

	// Seed realistic click history across the last 14 days so analytics charts render meaningfully.
	referrers := []string{"https://github.com/christoffer1009", "https://linkedin.com/in/christoffer", "", "https://news.ycombinator.com", "https://dev.to"}
	var events []domain.ClickEvent
	dayCounts := []int{2, 4, 3, 6, 5, 8, 7, 11, 9, 14, 12, 16, 13, 19}
	for i, count := range dayCounts {
		day := now.AddDate(0, 0, -(len(dayCounts) - 1 - i))
		for j := 0; j < count; j++ {
			events = append(events, domain.ClickEvent{
				Code:      "go-docs",
				Referer:   referrers[(i+j)%len(referrers)],
				UserAgent: "Mozilla/5.0",
				ClickedAt: day.Add(-time.Duration(j) * time.Minute),
			})
		}
		for j := 0; j < (count/2)+1; j++ {
			events = append(events, domain.ClickEvent{
				Code:      "pg16-rel",
				Referer:   referrers[(i+j+1)%len(referrers)],
				UserAgent: "Mozilla/5.0",
				ClickedAt: day.Add(-time.Duration(j) * time.Minute),
			})
		}
		if i >= 8 {
			for j := 0; j < 4; j++ {
				events = append(events, domain.ClickEvent{
					Code:      "redis-io",
					Referer:   referrers[(i+j+2)%len(referrers)],
					UserAgent: "Mozilla/5.0",
					ClickedAt: day.Add(-time.Duration(j) * time.Minute),
				})
			}
		}
	}
	return s.repo.RecordClicksBatch(ctx, events)
}

func (s *ShortenerService) formatShortURL(code string) string {
	return s.baseURL + "/" + code
}

func (s *ShortenerService) recordRedirect(code, referer, userAgent string, now time.Time) {
	s.redirectsTotal.Add(1)
	if s.worker != nil {
		s.worker.Enqueue(domain.ClickEvent{
			Code:      code,
			Referer:   referer,
			UserAgent: userAgent,
			ClickedAt: now,
		})
	}
}

func (s *ShortenerService) warmCache(ctx context.Context, link domain.Link) {
	ttl := s.cacheTTL
	if link.ExpiresAt != nil {
		remaining := time.Until(*link.ExpiresAt)
		if remaining <= 0 {
			return
		}
		if remaining < ttl {
			ttl = remaining
		}
	}
	if err := s.cache.Set(ctx, link.Code, cache.CachedLink{
		OriginalURL: link.OriginalURL,
		ExpiresAt:   link.ExpiresAt,
	}, ttl); err != nil {
		s.logger.Warn("cache warm failed", "code", link.Code, "error", err)
	}
}
