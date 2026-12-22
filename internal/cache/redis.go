package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const keyPrefix = "shortlink:v1:"

// RedisCache implements Cache using redis/go-redis/v9 with hit/miss metrics.
type RedisCache struct {
	client *redis.Client
	hits   atomic.Int64
	misses atomic.Int64
}

// NewRedisCache connects to Redis and verifies connectivity via Ping.
func NewRedisCache(ctx context.Context, addr, password string, db int) (*RedisCache, error) {
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           db,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  1 * time.Second,
		WriteTimeout: 1 * time.Second,
		PoolSize:     32,
	})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis (%s): %w", addr, err)
	}
	return &RedisCache{client: client}, nil
}

func (r *RedisCache) DriverName() string { return "redis" }

func (r *RedisCache) Get(ctx context.Context, code string) (CachedLink, bool, error) {
	raw, err := r.client.Get(ctx, keyPrefix+code).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			r.misses.Add(1)
			return CachedLink{}, false, nil
		}
		r.misses.Add(1)
		return CachedLink{}, false, err
	}

	var entry CachedLink
	if err := json.Unmarshal(raw, &entry); err != nil {
		r.misses.Add(1)
		return CachedLink{}, false, err
	}
	r.hits.Add(1)
	return entry, true, nil
}

func (r *RedisCache) Set(ctx context.Context, code string, entry CachedLink, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return r.client.Set(ctx, keyPrefix+code, payload, ttl).Err()
}

func (r *RedisCache) Delete(ctx context.Context, code string) error {
	return r.client.Del(ctx, keyPrefix+code).Err()
}

func (r *RedisCache) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

func (r *RedisCache) Stats() Stats {
	hits := r.hits.Load()
	misses := r.misses.Load()
	return Stats{
		Driver:  r.DriverName(),
		Hits:    hits,
		Misses:  misses,
		HitRate: hitRate(hits, misses),
	}
}

func (r *RedisCache) Close() error {
	return r.client.Close()
}
