package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/001_init.sql
var initMigrationSQL string

// PostgresRepository stores links and click analytics in PostgreSQL via pgxpool.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository connects to PostgreSQL, verifies reachability, and applies idempotent migrations.
func NewPostgresRepository(ctx context.Context, databaseURL string) (*PostgresRepository, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 25
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if _, err := pool.Exec(ctx, initMigrationSQL); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply postgres migrations: %w", err)
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) DriverName() string { return "postgres" }

func (r *PostgresRepository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r *PostgresRepository) Close() {
	r.pool.Close()
}

func (r *PostgresRepository) Create(ctx context.Context, link domain.Link) (domain.Link, error) {
	const q = `
		INSERT INTO links (code, original_url, title, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, code, original_url, title, clicks_count, expires_at, created_at, last_click_at`

	createdAt := link.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	var out domain.Link
	err := r.pool.QueryRow(ctx, q,
		link.Code,
		link.OriginalURL,
		link.Title,
		link.ExpiresAt,
		createdAt,
	).Scan(
		&out.ID,
		&out.Code,
		&out.OriginalURL,
		&out.Title,
		&out.ClicksCount,
		&out.ExpiresAt,
		&out.CreatedAt,
		&out.LastClickAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.Link{}, domain.ErrCodeConflict
		}
		return domain.Link{}, fmt.Errorf("insert link: %w", err)
	}
	return out, nil
}

func (r *PostgresRepository) GetByCode(ctx context.Context, code string) (domain.Link, error) {
	const q = `
		SELECT id, code, original_url, title, clicks_count, expires_at, created_at, last_click_at
		FROM links
		WHERE code = $1`

	var out domain.Link
	err := r.pool.QueryRow(ctx, q, code).Scan(
		&out.ID,
		&out.Code,
		&out.OriginalURL,
		&out.Title,
		&out.ClicksCount,
		&out.ExpiresAt,
		&out.CreatedAt,
		&out.LastClickAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Link{}, domain.ErrNotFound
		}
		return domain.Link{}, fmt.Errorf("get link by code: %w", err)
	}
	return out, nil
}

func (r *PostgresRepository) List(ctx context.Context, query domain.ListLinksQuery) (domain.ListLinksResult, error) {
	limit := query.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	offset := query.Offset
	if offset < 0 {
		offset = 0
	}

	var res domain.ListLinksResult
	const summarySQL = `
		SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE expires_at IS NULL OR expires_at > NOW()) AS active_count,
			COUNT(*) FILTER (WHERE expires_at IS NOT NULL AND expires_at <= NOW()) AS expired_count,
			COALESCE(SUM(clicks_count), 0) AS total_clicks
		FROM links`

	if err := r.pool.QueryRow(ctx, summarySQL).Scan(
		&res.Total,
		&res.ActiveCount,
		&res.ExpiredCount,
		&res.TotalClicks,
	); err != nil {
		return domain.ListLinksResult{}, fmt.Errorf("summarize links: %w", err)
	}

	var (
		rows pgx.Rows
		err  error
	)
	if query.Search != "" {
		like := "%" + query.Search + "%"
		rows, err = r.pool.Query(ctx, `
			SELECT id, code, original_url, title, clicks_count, expires_at, created_at, last_click_at
			FROM links
			WHERE code ILIKE $1 OR original_url ILIKE $1 OR title ILIKE $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2 OFFSET $3`, like, limit, offset)
	} else {
		rows, err = r.pool.Query(ctx, `
			SELECT id, code, original_url, title, clicks_count, expires_at, created_at, last_click_at
			FROM links
			ORDER BY created_at DESC, id DESC
			LIMIT $1 OFFSET $2`, limit, offset)
	}
	if err != nil {
		return domain.ListLinksResult{}, fmt.Errorf("list links: %w", err)
	}
	defer rows.Close()

	res.Items = make([]domain.Link, 0)
	for rows.Next() {
		var l domain.Link
		if err := rows.Scan(
			&l.ID, &l.Code, &l.OriginalURL, &l.Title,
			&l.ClicksCount, &l.ExpiresAt, &l.CreatedAt, &l.LastClickAt,
		); err != nil {
			return domain.ListLinksResult{}, fmt.Errorf("scan link: %w", err)
		}
		res.Items = append(res.Items, l)
	}
	if err := rows.Err(); err != nil {
		return domain.ListLinksResult{}, fmt.Errorf("iterate links: %w", err)
	}
	return res, nil
}

func (r *PostgresRepository) Delete(ctx context.Context, code string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM links WHERE code = $1`, code)
	if err != nil {
		return fmt.Errorf("delete link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RecordClicksBatch atomically increments counters and records click events in one transaction.
// Deleted codes are skipped safely via WHERE EXISTS so async flushes never fail due to deletion races.
func (r *PostgresRepository) RecordClicksBatch(ctx context.Context, events []domain.ClickEvent) error {
	if len(events) == 0 {
		return nil
	}

	type agg struct {
		count int64
		last  time.Time
	}
	byCode := make(map[string]agg, len(events))
	for _, ev := range events {
		cur := byCode[ev.Code]
		cur.count++
		if ev.ClickedAt.After(cur.last) {
			cur.last = ev.ClickedAt
		}
		byCode[ev.Code] = cur
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin click batch tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	batch := &pgx.Batch{}
	for code, a := range byCode {
		batch.Queue(`
			UPDATE links
			SET clicks_count = clicks_count + $1::bigint,
			    last_click_at = GREATEST(COALESCE(last_click_at, $2::timestamptz), $2::timestamptz)
			WHERE code = $3::varchar`, a.count, a.last, code)
	}
	for _, ev := range events {
		ua := ev.UserAgent
		if len(ua) > 250 {
			ua = ua[:250]
		}
		ref := domain.NormalizeReferrer(ev.Referer)
		batch.Queue(`
			INSERT INTO click_events (link_code, referer, user_agent, clicked_at)
			SELECT $1::varchar, $2::varchar, $3::varchar, $4::timestamptz
			WHERE EXISTS (SELECT 1 FROM links WHERE code = $1::varchar)`,
			ev.Code, ref, ua, ev.ClickedAt)
	}

	br := tx.SendBatch(ctx, batch)
	for i := 0; i < batch.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("exec click batch item %d: %w", i, err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("close click batch: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit click batch tx: %w", err)
	}
	return nil
}

func (r *PostgresRepository) GetStats(ctx context.Context, code string, days int) (domain.LinkStats, error) {
	if days <= 0 || days > 90 {
		days = 14
	}

	link, err := r.GetByCode(ctx, code)
	if err != nil {
		return domain.LinkStats{}, err
	}

	now := time.Now().UTC()
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))

	rows, err := r.pool.Query(ctx, `
		SELECT TO_CHAR(clicked_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, COUNT(*) AS total
		FROM click_events
		WHERE link_code = $1 AND clicked_at >= $2
		GROUP BY day
		ORDER BY day ASC`, code, startDay)
	if err != nil {
		return domain.LinkStats{}, fmt.Errorf("query daily clicks: %w", err)
	}
	defer rows.Close()

	dailyMap := make(map[string]int64, days)
	for rows.Next() {
		var day string
		var total int64
		if err := rows.Scan(&day, &total); err != nil {
			return domain.LinkStats{}, fmt.Errorf("scan daily click: %w", err)
		}
		dailyMap[day] = total
	}
	if err := rows.Err(); err != nil {
		return domain.LinkStats{}, fmt.Errorf("iterate daily clicks: %w", err)
	}

	daily := make([]domain.DailyClick, 0, days)
	for i := 0; i < days; i++ {
		d := startDay.AddDate(0, 0, i).Format("2006-01-02")
		daily = append(daily, domain.DailyClick{
			Date:   d,
			Clicks: dailyMap[d],
		})
	}

	refRows, err := r.pool.Query(ctx, `
		SELECT referer, COUNT(*) AS total
		FROM click_events
		WHERE link_code = $1
		GROUP BY referer
		ORDER BY total DESC, referer ASC
		LIMIT 6`, code)
	if err != nil {
		return domain.LinkStats{}, fmt.Errorf("query referrers: %w", err)
	}
	defer refRows.Close()

	referrers := make([]domain.ReferrerStat, 0)
	for refRows.Next() {
		var s domain.ReferrerStat
		if err := refRows.Scan(&s.Source, &s.Clicks); err != nil {
			return domain.LinkStats{}, fmt.Errorf("scan referrer: %w", err)
		}
		referrers = append(referrers, s)
	}
	if err := refRows.Err(); err != nil {
		return domain.LinkStats{}, fmt.Errorf("iterate referrers: %w", err)
	}

	return domain.LinkStats{
		Link:         link,
		DailyClicks:  daily,
		TopReferrers: referrers,
	}, nil
}
