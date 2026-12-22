package domain

import (
	"errors"
	"time"
)

var (
	ErrNotFound      = errors.New("short link not found")
	ErrExpired       = errors.New("short link has expired")
	ErrCodeConflict  = errors.New("short code already in use")
	ErrInvalidURL    = errors.New("invalid target URL")
	ErrInvalidAlias  = errors.New("invalid custom alias")
	ErrReservedAlias = errors.New("alias is reserved")
	ErrRateLimited   = errors.New("rate limit exceeded")
)

// Link represents a persisted shortened URL record.
type Link struct {
	ID          int64      `json:"id"`
	Code        string     `json:"code"`
	OriginalURL string     `json:"original_url"`
	ShortURL    string     `json:"short_url,omitempty"`
	Title       string     `json:"title,omitempty"`
	ClicksCount int64      `json:"clicks_count"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at"`
	LastClickAt *time.Time `json:"last_click_at"`
}

// IsExpired reports whether the link has passed its optional expiration deadline.
func (l Link) IsExpired(now time.Time) bool {
	return l.ExpiresAt != nil && !now.Before(*l.ExpiresAt)
}

// CreateLinkInput carries validated parameters for creating a shortened link.
type CreateLinkInput struct {
	OriginalURL string
	CustomAlias string
	Title       string
	ExpiresIn   *time.Duration
}

// ListLinksQuery filters and paginates the link list.
type ListLinksQuery struct {
	Search string
	Limit  int
	Offset int
}

// ListLinksResult holds a page of links plus aggregate totals.
type ListLinksResult struct {
	Items        []Link `json:"items"`
	Total        int64  `json:"total"`
	ActiveCount  int64  `json:"active_count"`
	ExpiredCount int64  `json:"expired_count"`
	TotalClicks  int64  `json:"total_clicks"`
}

// ClickEvent represents a single redirect hit queued for asynchronous persistence.
type ClickEvent struct {
	Code      string
	Referer   string
	UserAgent string
	ClickedAt time.Time
}

// DailyClick holds aggregated clicks for a single UTC calendar day.
type DailyClick struct {
	Date   string `json:"date"`
	Clicks int64  `json:"clicks"`
}

// ReferrerStat holds click counts grouped by normalized referrer host.
type ReferrerStat struct {
	Source string `json:"source"`
	Clicks int64  `json:"clicks"`
}

// LinkStats aggregates click analytics for a short link.
type LinkStats struct {
	Link         Link           `json:"link"`
	DailyClicks  []DailyClick   `json:"daily_clicks"`
	TopReferrers []ReferrerStat `json:"top_referrers"`
}
