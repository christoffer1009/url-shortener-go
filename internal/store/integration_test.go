package store_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/analytics"
	"github.com/christoffer1009/url-shortener-go/internal/cache"
	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/christoffer1009/url-shortener-go/internal/service"
	"github.com/christoffer1009/url-shortener-go/internal/store"
)

// TestPostgresAndRedisIntegration exercises the real PostgreSQL 16 repository and Redis 7 cache-aside
// layer when TEST_DATABASE_URL and TEST_REDIS_ADDR are provided (executed in GitHub Actions CI).
func TestPostgresAndRedisIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisAddr := os.Getenv("TEST_REDIS_ADDR")
	if dbURL == "" || redisAddr == "" {
		t.Skip("skipping real Postgres+Redis integration test (set TEST_DATABASE_URL and TEST_REDIS_ADDR to run)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repo, err := store.NewPostgresRepository(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer repo.Close()

	redisCache, err := cache.NewRedisCache(ctx, redisAddr, os.Getenv("TEST_REDIS_PASSWORD"), 0)
	if err != nil {
		t.Fatalf("connect redis: %v", err)
	}
	defer func() { _ = redisCache.Close() }()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	t.Cleanup(func() {
		if t.Failed() && logBuf.Len() > 0 {
			t.Logf("worker logs:\n%s", logBuf.String())
		}
	})
	worker := analytics.NewWorker(repo, logger, 128, 5, 50*time.Millisecond)
	svc := service.NewShortenerService(
		repo,
		redisCache,
		worker,
		domain.NewCryptoBase62Generator(),
		domain.NewURLValidator("http://localhost:8080", false),
		logger,
		"http://localhost:8080",
		5*time.Minute,
	)

	code := "it-" + time.Now().UTC().Format("150405")
	expiresIn := 2 * time.Hour
	created, err := svc.Create(ctx, domain.CreateLinkInput{
		OriginalURL: "https://www.postgresql.org/docs/16/",
		CustomAlias: code,
		Title:       "Postgres 16 Integration Test",
		ExpiresIn:   &expiresIn,
	})
	if err != nil {
		t.Fatalf("create link in postgres: %v", err)
	}
	t.Cleanup(func() {
		_ = svc.Delete(context.Background(), code)
	})

	// Duplicate code must map PostgreSQL 23505 -> domain.ErrCodeConflict
	_, err = svc.Create(ctx, domain.CreateLinkInput{
		OriginalURL: "https://example.com",
		CustomAlias: code,
	})
	if !errors.Is(err, domain.ErrCodeConflict) {
		t.Fatalf("expected ErrCodeConflict on Postgres UNIQUE violation, got %v", err)
	}

	// Resolve twice: first warms/hits Redis, second definitely hits Redis
	for i := 0; i < 2; i++ {
		target, err := svc.Resolve(ctx, created.Code, "https://github.com/christoffer1009", "Go-Integration-Test")
		if err != nil {
			t.Fatalf("resolve #%d failed: %v", i+1, err)
		}
		if target != "https://www.postgresql.org/docs/16/" {
			t.Fatalf("unexpected redirect target: %q", target)
		}
	}
	if redisCache.Stats().Hits < 2 {
		t.Fatalf("expected Redis cache hits >= 2, got %d", redisCache.Stats().Hits)
	}

	// Stop worker cleanly to flush batch into PostgreSQL
	worker.Stop(ctx)
	if wStats := worker.Stats(); wStats.FlushErrs != 0 || wStats.Flushed != 2 {
		t.Fatalf("unexpected worker flush stats: %+v", wStats)
	}

	stats, err := svc.GetStats(ctx, created.Code, 14)
	if err != nil {
		t.Fatalf("get stats from postgres: %v", err)
	}
	if stats.Link.ClicksCount != 2 {
		t.Fatalf("expected 2 persisted clicks in Postgres, got %d", stats.Link.ClicksCount)
	}
	if len(stats.DailyClicks) != 14 {
		t.Fatalf("expected 14 daily click buckets, got %d", len(stats.DailyClicks))
	}
	if len(stats.TopReferrers) == 0 || stats.TopReferrers[0].Source != "github.com" {
		t.Fatalf("expected top referrer github.com in Postgres, got %+v", stats.TopReferrers)
	}

	// Delete must remove row from Postgres and evict key from Redis
	if err := svc.Delete(ctx, created.Code); err != nil {
		t.Fatalf("delete link: %v", err)
	}
	if _, err := svc.Resolve(ctx, created.Code, "", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete + Redis eviction, got %v", err)
	}
}
