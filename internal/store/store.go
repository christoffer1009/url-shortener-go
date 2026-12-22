package store

import (
	"context"

	"github.com/christoffer1009/url-shortener-go/internal/domain"
)

// Repository defines persistence operations for shortened links and click analytics.
type Repository interface {
	DriverName() string
	Create(ctx context.Context, link domain.Link) (domain.Link, error)
	GetByCode(ctx context.Context, code string) (domain.Link, error)
	List(ctx context.Context, query domain.ListLinksQuery) (domain.ListLinksResult, error)
	Delete(ctx context.Context, code string) error
	RecordClicksBatch(ctx context.Context, events []domain.ClickEvent) error
	GetStats(ctx context.Context, code string, days int) (domain.LinkStats, error)
	Ping(ctx context.Context) error
	Close()
}
