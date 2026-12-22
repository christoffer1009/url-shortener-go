package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

type memItem struct {
	entry     CachedLink
	expiresAt time.Time
}

// MemoryCache is a concurrency-safe TTL cache with hit/miss metrics.
type MemoryCache struct {
	mu     sync.RWMutex
	items  map[string]memItem
	hits   atomic.Int64
	misses atomic.Int64
}

// NewMemoryCache constructs an in-memory TTL cache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		items: make(map[string]memItem),
	}
}

func (m *MemoryCache) DriverName() string         { return "memory" }
func (m *MemoryCache) Ping(context.Context) error { return nil }
func (m *MemoryCache) Close() error               { return nil }

func (m *MemoryCache) Get(_ context.Context, code string) (CachedLink, bool, error) {
	now := time.Now()

	m.mu.RLock()
	item, ok := m.items[code]
	m.mu.RUnlock()

	if !ok {
		m.misses.Add(1)
		return CachedLink{}, false, nil
	}
	if !item.expiresAt.IsZero() && now.After(item.expiresAt) {
		m.mu.Lock()
		if cur, exists := m.items[code]; exists && now.After(cur.expiresAt) {
			delete(m.items, code)
		}
		m.mu.Unlock()
		m.misses.Add(1)
		return CachedLink{}, false, nil
	}

	m.hits.Add(1)
	return item.entry, true, nil
}

func (m *MemoryCache) Set(_ context.Context, code string, entry CachedLink, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	m.mu.Lock()
	m.items[code] = memItem{
		entry:     entry,
		expiresAt: time.Now().Add(ttl),
	}
	m.mu.Unlock()
	return nil
}

func (m *MemoryCache) Delete(_ context.Context, code string) error {
	m.mu.Lock()
	delete(m.items, code)
	m.mu.Unlock()
	return nil
}

func (m *MemoryCache) Stats() Stats {
	hits := m.hits.Load()
	misses := m.misses.Load()
	return Stats{
		Driver:  m.DriverName(),
		Hits:    hits,
		Misses:  misses,
		HitRate: hitRate(hits, misses),
	}
}
