package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/analytics"
	"github.com/christoffer1009/url-shortener-go/internal/cache"
	"github.com/christoffer1009/url-shortener-go/internal/config"
	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/christoffer1009/url-shortener-go/internal/httpapi"
	"github.com/christoffer1009/url-shortener-go/internal/service"
	"github.com/christoffer1009/url-shortener-go/internal/store"
	"github.com/christoffer1009/url-shortener-go/internal/webui"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}

	logger := newLogger(cfg.LogFormat)
	slog.SetDefault(logger)

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelStartup()

	repo, err := initRepository(startupCtx, cfg)
	if err != nil {
		logger.Error("failed to initialize repository", "driver", cfg.StorageDriver, "error", err)
		os.Exit(1)
	}
	defer repo.Close()

	cacheClient, err := initCache(startupCtx, cfg)
	if err != nil {
		logger.Error("failed to initialize cache", "driver", cfg.CacheDriver, "error", err)
		os.Exit(1)
	}
	defer func() {
		_ = cacheClient.Close()
	}()

	worker := analytics.NewWorker(repo, logger, cfg.ClickBufferSize, cfg.ClickBatchSize, cfg.ClickFlushInterval)
	validator := domain.NewURLValidator(cfg.BaseURL, cfg.AllowPrivateURLs)
	codegen := domain.NewCryptoBase62Generator()
	svc := service.NewShortenerService(repo, cacheClient, worker, codegen, validator, logger, cfg.BaseURL, cfg.CacheTTL)

	if cfg.SeedDemo {
		if err := svc.SeedDemoLinks(startupCtx); err != nil {
			logger.Warn("demo seed skipped due to error", "error", err)
		}
	}

	uiFS, err := webui.DistFS()
	if err != nil {
		logger.Warn("embedded UI unavailable", "error", err)
	}

	rateLimiter := httpapi.NewRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst)
	defer rateLimiter.Close()

	router := httpapi.NewRouter(svc, logger, uiFS, cfg.CORSAllowedOrigins, rateLimiter)

	srv := &http.Server{
		Addr:              ":" + cfg.AppPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("url-shortener server listening",
			"addr", srv.Addr,
			"base_url", cfg.BaseURL,
			"storage", repo.DriverName(),
			"cache", cacheClient.DriverName(),
			"env", cfg.AppEnv,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case err := <-serverErr:
		if err != nil {
			logger.Error("server crashed", "error", err)
			os.Exit(1)
		}
	case <-sigCtx.Done():
		logger.Info("shutdown signal received, draining connections and click queue")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown error", "error", err)
	}
	worker.Stop(shutdownCtx)
	logger.Info("graceful shutdown complete", "clicks_flushed", worker.Stats().Flushed)
}

func newLogger(format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

func initRepository(ctx context.Context, cfg config.Config) (store.Repository, error) {
	if cfg.StorageDriver == "postgres" {
		return store.NewPostgresRepository(ctx, cfg.DatabaseURL)
	}
	return store.NewMemoryRepository(), nil
}

func initCache(ctx context.Context, cfg config.Config) (cache.Cache, error) {
	if cfg.CacheDriver == "redis" {
		return cache.NewRedisCache(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	}
	return cache.NewMemoryCache(), nil
}
