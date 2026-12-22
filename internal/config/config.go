package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings loaded once at process startup.
type Config struct {
	AppEnv             string
	AppPort            string
	BaseURL            string
	StorageDriver      string // "postgres" or "memory"
	DatabaseURL        string
	CacheDriver        string // "redis" or "memory"
	RedisAddr          string
	RedisPassword      string
	RedisDB            int
	CacheTTL           time.Duration
	CORSAllowedOrigins []string
	RateLimitRPS       float64
	RateLimitBurst     int
	LogFormat          string // "json" or "text"
	AllowPrivateURLs   bool
	SeedDemo           bool
	ClickBufferSize    int
	ClickFlushInterval time.Duration
	ClickBatchSize     int
}

// Load reads configuration from environment variables with safe defaults.
func Load() (Config, error) {
	port := getEnv("APP_PORT", "8080")
	baseURL := strings.TrimRight(getEnv("BASE_URL", "http://localhost:"+port), "/")

	redisDB, err := getEnvInt("REDIS_DB", 0)
	if err != nil {
		return Config{}, fmt.Errorf("invalid REDIS_DB: %w", err)
	}

	cacheTTL, err := getEnvDuration("CACHE_TTL", 15*time.Minute)
	if err != nil {
		return Config{}, fmt.Errorf("invalid CACHE_TTL: %w", err)
	}

	rps, err := getEnvFloat("RATE_LIMIT_RPS", 20)
	if err != nil {
		return Config{}, fmt.Errorf("invalid RATE_LIMIT_RPS: %w", err)
	}

	burst, err := getEnvInt("RATE_LIMIT_BURST", 40)
	if err != nil {
		return Config{}, fmt.Errorf("invalid RATE_LIMIT_BURST: %w", err)
	}

	clickBuffer, err := getEnvInt("CLICK_BUFFER_SIZE", 4096)
	if err != nil {
		return Config{}, fmt.Errorf("invalid CLICK_BUFFER_SIZE: %w", err)
	}

	clickFlush, err := getEnvDuration("CLICK_FLUSH_INTERVAL", 500*time.Millisecond)
	if err != nil {
		return Config{}, fmt.Errorf("invalid CLICK_FLUSH_INTERVAL: %w", err)
	}

	clickBatch, err := getEnvInt("CLICK_BATCH_SIZE", 100)
	if err != nil {
		return Config{}, fmt.Errorf("invalid CLICK_BATCH_SIZE: %w", err)
	}

	storageDriver := strings.ToLower(getEnv("STORAGE_DRIVER", ""))
	databaseURL := getEnv("DATABASE_URL", "")
	if storageDriver == "" {
		if databaseURL != "" {
			storageDriver = "postgres"
		} else {
			storageDriver = "memory"
		}
	}
	if storageDriver != "postgres" && storageDriver != "memory" {
		return Config{}, fmt.Errorf("unsupported STORAGE_DRIVER %q (use postgres or memory)", storageDriver)
	}
	if storageDriver == "postgres" && databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required when STORAGE_DRIVER=postgres")
	}

	cacheDriver := strings.ToLower(getEnv("CACHE_DRIVER", ""))
	redisAddr := getEnv("REDIS_ADDR", "")
	if cacheDriver == "" {
		if redisAddr != "" {
			cacheDriver = "redis"
		} else {
			cacheDriver = "memory"
		}
	}
	if cacheDriver != "redis" && cacheDriver != "memory" {
		return Config{}, fmt.Errorf("unsupported CACHE_DRIVER %q (use redis or memory)", cacheDriver)
	}
	if cacheDriver == "redis" && redisAddr == "" {
		redisAddr = "127.0.0.1:6379"
	}

	originsRaw := getEnv("CORS_ALLOWED_ORIGINS", baseURL+",http://localhost:5173,http://127.0.0.1:5173")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			origins = append(origins, o)
		}
	}

	appEnv := strings.ToLower(getEnv("APP_ENV", "development"))
	defaultLogFormat := "text"
	if appEnv == "production" {
		defaultLogFormat = "json"
	}

	return Config{
		AppEnv:             appEnv,
		AppPort:            port,
		BaseURL:            baseURL,
		StorageDriver:      storageDriver,
		DatabaseURL:        databaseURL,
		CacheDriver:        cacheDriver,
		RedisAddr:          redisAddr,
		RedisPassword:      getEnv("REDIS_PASSWORD", ""),
		RedisDB:            redisDB,
		CacheTTL:           cacheTTL,
		CORSAllowedOrigins: origins,
		RateLimitRPS:       rps,
		RateLimitBurst:     burst,
		LogFormat:          strings.ToLower(getEnv("LOG_FORMAT", defaultLogFormat)),
		AllowPrivateURLs:   getEnvBool("ALLOW_PRIVATE_URLS", false),
		SeedDemo:           getEnvBool("SEED_DEMO", storageDriver == "memory"),
		ClickBufferSize:    clickBuffer,
		ClickFlushInterval: clickFlush,
		ClickBatchSize:     clickBatch,
	}, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

func getEnvInt(key string, fallback int) (int, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	return strconv.Atoi(strings.TrimSpace(v))
}

func getEnvFloat(key string, fallback float64) (float64, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	return strconv.ParseFloat(strings.TrimSpace(v), 64)
}

func getEnvBool(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return b
}

func getEnvDuration(key string, fallback time.Duration) (time.Duration, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	return time.ParseDuration(strings.TrimSpace(v))
}
