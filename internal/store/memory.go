package store

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/domain"
)

// MemoryRepository is a thread-safe in-memory Repository implementation used
// for fast race-tested unit suites and zero-dependency local demos.
type MemoryRepository struct {
	mu     sync.RWMutex
	nextID int64
	links  map[string]domain.Link
	clicks map[string][]domain.ClickEvent
}

// NewMemoryRepository returns an empty thread-safe in-memory store.
func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		links:  make(map[string]domain.Link),
		clicks: make(map[string][]domain.ClickEvent),
	}
}

func (m *MemoryRepository) DriverName() string         { return "memory" }
func (m *MemoryRepository) Ping(context.Context) error { return nil }
func (m *MemoryRepository) Close()                     {}

func (m *MemoryRepository) Create(_ context.Context, link domain.Link) (domain.Link, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.links[link.Code]; exists {
		return domain.Link{}, domain.ErrCodeConflict
	}

	m.nextID++
	link.ID = m.nextID
	if link.CreatedAt.IsZero() {
		link.CreatedAt = time.Now().UTC()
	}
	m.links[link.Code] = cloneLink(link)
	return cloneLink(link), nil
}

func (m *MemoryRepository) GetByCode(_ context.Context, code string) (domain.Link, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	link, ok := m.links[code]
	if !ok {
		return domain.Link{}, domain.ErrNotFound
	}
	return cloneLink(link), nil
}

func (m *MemoryRepository) List(_ context.Context, query domain.ListLinksQuery) (domain.ListLinksResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := time.Now().UTC()
	limit := query.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	offset := query.Offset
	if offset < 0 {
		offset = 0
	}

	search := strings.ToLower(strings.TrimSpace(query.Search))
	matched := make([]domain.Link, 0, len(m.links))
	var res domain.ListLinksResult

	for _, l := range m.links {
		res.Total++
		res.TotalClicks += l.ClicksCount
		if l.IsExpired(now) {
			res.ExpiredCount++
		} else {
			res.ActiveCount++
		}
		if search != "" {
			if !strings.Contains(strings.ToLower(l.Code), search) &&
				!strings.Contains(strings.ToLower(l.OriginalURL), search) &&
				!strings.Contains(strings.ToLower(l.Title), search) {
				continue
			}
		}
		matched = append(matched, cloneLink(l))
	}

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].CreatedAt.After(matched[j].CreatedAt)
		}
		return matched[i].ID > matched[j].ID
	})

	if offset >= len(matched) {
		res.Items = []domain.Link{}
		return res, nil
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	res.Items = matched[offset:end]
	return res, nil
}

func (m *MemoryRepository) Delete(_ context.Context, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.links[code]; !ok {
		return domain.ErrNotFound
	}
	delete(m.links, code)
	delete(m.clicks, code)
	return nil
}

func (m *MemoryRepository) RecordClicksBatch(_ context.Context, events []domain.ClickEvent) error {
	if len(events) == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, ev := range events {
		link, ok := m.links[ev.Code]
		if !ok {
			continue
		}
		link.ClicksCount++
		ts := ev.ClickedAt.UTC()
		if link.LastClickAt == nil || ts.After(*link.LastClickAt) {
			copyTS := ts
			link.LastClickAt = &copyTS
		}
		m.links[ev.Code] = link

		ev.Referer = domain.NormalizeReferrer(ev.Referer)
		ev.ClickedAt = ts
		m.clicks[ev.Code] = append(m.clicks[ev.Code], ev)
	}
	return nil
}

func (m *MemoryRepository) GetStats(_ context.Context, code string, days int) (domain.LinkStats, error) {
	if days <= 0 || days > 90 {
		days = 14
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	link, ok := m.links[code]
	if !ok {
		return domain.LinkStats{}, domain.ErrNotFound
	}

	now := time.Now().UTC()
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))

	dailyMap := make(map[string]int64, days)
	refMap := make(map[string]int64)

	for _, ev := range m.clicks[code] {
		refMap[ev.Referer]++
		if !ev.ClickedAt.Before(startDay) {
			dayKey := ev.ClickedAt.UTC().Format("2006-01-02")
			dailyMap[dayKey]++
		}
	}

	daily := make([]domain.DailyClick, 0, days)
	for i := 0; i < days; i++ {
		dayKey := startDay.AddDate(0, 0, i).Format("2006-01-02")
		daily = append(daily, domain.DailyClick{
			Date:   dayKey,
			Clicks: dailyMap[dayKey],
		})
	}

	referrers := make([]domain.ReferrerStat, 0, len(refMap))
	for src, count := range refMap {
		referrers = append(referrers, domain.ReferrerStat{Source: src, Clicks: count})
	}
	sort.Slice(referrers, func(i, j int) bool {
		if referrers[i].Clicks != referrers[j].Clicks {
			return referrers[i].Clicks > referrers[j].Clicks
		}
		return referrers[i].Source < referrers[j].Source
	})
	if len(referrers) > 6 {
		referrers = referrers[:6]
	}

	return domain.LinkStats{
		Link:         cloneLink(link),
		DailyClicks:  daily,
		TopReferrers: referrers,
	}, nil
}

func cloneLink(l domain.Link) domain.Link {
	if l.ExpiresAt != nil {
		t := *l.ExpiresAt
		l.ExpiresAt = &t
	}
	if l.LastClickAt != nil {
		t := *l.LastClickAt
		l.LastClickAt = &t
	}
	return l
}
