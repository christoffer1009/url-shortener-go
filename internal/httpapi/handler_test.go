package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/analytics"
	"github.com/christoffer1009/url-shortener-go/internal/cache"
	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/christoffer1009/url-shortener-go/internal/httpapi"
	"github.com/christoffer1009/url-shortener-go/internal/service"
	"github.com/christoffer1009/url-shortener-go/internal/store"
	"github.com/christoffer1009/url-shortener-go/internal/webui"
)

type testEnv struct {
	repo    *store.MemoryRepository
	cache   *cache.MemoryCache
	worker  *analytics.Worker
	svc     *service.ShortenerService
	handler http.Handler
	rl      *httpapi.RateLimiter
}

func newTestEnv(t *testing.T, codegen domain.CodeGenerator, rps float64, burst int) *testEnv {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := store.NewMemoryRepository()
	memCache := cache.NewMemoryCache()
	worker := analytics.NewWorker(repo, logger, 512, 10, 20*time.Millisecond)
	validator := domain.NewURLValidator("http://short.local", false)
	if codegen == nil {
		codegen = domain.NewCryptoBase62Generator()
	}
	svc := service.NewShortenerService(repo, memCache, worker, codegen, validator, logger, "http://short.local", 5*time.Minute)
	uiFS, _ := webui.DistFS()
	rl := httpapi.NewRateLimiter(rps, burst)
	router := httpapi.NewRouter(svc, logger, uiFS, []string{"https://app.example.com"}, rl)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		worker.Stop(ctx)
		rl.Close()
		repo.Close()
		_ = memCache.Close()
	})

	return &testEnv{
		repo:    repo,
		cache:   memCache,
		worker:  worker,
		svc:     svc,
		handler: router,
		rl:      rl,
	}
}

type scriptedCodeGen struct {
	mu    sync.Mutex
	codes []string
	idx   int
}

func (s *scriptedCodeGen) Generate(_ int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.codes[s.idx%len(s.codes)]
	s.idx++
	return c, nil
}

func TestShortenRedirectCacheAndAnalyticsLifecycle(t *testing.T) {
	env := newTestEnv(t, nil, 0, 0)

	// 1. Create short link with custom alias
	body := `{"original_url":"https://go.dev/doc/effective_go","custom_alias":"go-guide","title":"Effective Go","expires_in_hours":24}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", "trace-123")
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Request-Id"); got != "trace-123" {
		t.Fatalf("expected echoed X-Request-Id trace-123, got %q", got)
	}

	var created domain.Link
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if created.Code != "go-guide" || created.ShortURL != "http://short.local/go-guide" {
		t.Fatalf("unexpected created link: %+v", created)
	}

	// 2. Duplicate custom alias returns 409 Conflict
	dupReq := httptest.NewRequest(http.MethodPost, "/api/v1/links", strings.NewReader(body))
	dupRec := httptest.NewRecorder()
	env.handler.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate alias, got %d", dupRec.Code)
	}

	// 3. Redirect hits cache and returns 302 with no-store
	for i := 0; i < 3; i++ {
		rReq := httptest.NewRequest(http.MethodGet, "/go-guide", nil)
		rReq.Header.Set("Referer", "https://github.com/christoffer1009")
		rRec := httptest.NewRecorder()
		env.handler.ServeHTTP(rRec, rReq)

		if rRec.Code != http.StatusFound {
			t.Fatalf("expected 302 Found, got %d", rRec.Code)
		}
		if loc := rRec.Header().Get("Location"); loc != "https://go.dev/doc/effective_go" {
			t.Fatalf("unexpected Location header: %q", loc)
		}
		if cc := rRec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected no-store Cache-Control, got %q", cc)
		}
	}

	if hits := env.cache.Stats().Hits; hits < 3 {
		t.Fatalf("expected at least 3 cache hits from warmed entry, got %d", hits)
	}

	// Wait for async click batch worker to flush
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if env.worker.Stats().Flushed >= 3 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 4. Verify analytics stats reflect flushed clicks and normalized referrer
	statsRec := httptest.NewRecorder()
	env.handler.ServeHTTP(statsRec, httptest.NewRequest(http.MethodGet, "/api/v1/links/go-guide/stats?days=14", nil))
	if statsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on stats, got %d", statsRec.Code)
	}
	var stats domain.LinkStats
	if err := json.Unmarshal(statsRec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Link.ClicksCount != 3 {
		t.Fatalf("expected 3 flushed clicks, got %d", stats.Link.ClicksCount)
	}
	if len(stats.DailyClicks) != 14 {
		t.Fatalf("expected 14 daily buckets, got %d", len(stats.DailyClicks))
	}
	if len(stats.TopReferrers) == 0 || stats.TopReferrers[0].Source != "github.com" {
		t.Fatalf("expected top referrer github.com, got %+v", stats.TopReferrers)
	}

	// 5. QR SVG endpoint
	qrRec := httptest.NewRecorder()
	env.handler.ServeHTTP(qrRec, httptest.NewRequest(http.MethodGet, "/api/v1/links/go-guide/qr", nil))
	if qrRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on QR endpoint, got %d", qrRec.Code)
	}
	if ct := qrRec.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Fatalf("expected SVG content type, got %q", ct)
	}
	if !strings.Contains(qrRec.Body.String(), "<svg") {
		t.Fatalf("expected SVG body, got %q", qrRec.Body.String())
	}

	// 6. Delete evicts cache immediately
	delRec := httptest.NewRecorder()
	env.handler.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/links/go-guide", nil))
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d", delRec.Code)
	}

	afterDelRec := httptest.NewRecorder()
	env.handler.ServeHTTP(afterDelRec, httptest.NewRequest(http.MethodGet, "/go-guide", nil))
	if afterDelRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete + cache eviction, got %d", afterDelRec.Code)
	}
}

func TestCollisionRetryRecoversAutomatically(t *testing.T) {
	gen := &scriptedCodeGen{codes: []string{"collide", "collide", "fresh99"}}
	env := newTestEnv(t, gen, 0, 0)

	// Pre-populate colliding code
	_, err := env.repo.Create(context.Background(), domain.Link{
		Code:        "collide",
		OriginalURL: "https://existing.example.com",
	})
	if err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", strings.NewReader(`{"original_url":"https://new.example.com"}`))
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected collision retry to succeed with 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var link domain.Link
	if err := json.Unmarshal(rec.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	if link.Code != "fresh99" {
		t.Fatalf("expected retry to select fresh99, got %q", link.Code)
	}
}

func TestExpiredLinkReturns410GoneAndMissingReturns404(t *testing.T) {
	env := newTestEnv(t, nil, 0, 0)

	past := time.Now().UTC().Add(-5 * time.Minute)
	_, err := env.repo.Create(context.Background(), domain.Link{
		Code:        "oldlink",
		OriginalURL: "https://example.com/expired",
		ExpiresAt:   &past,
	})
	if err != nil {
		t.Fatal(err)
	}

	expiredRec := httptest.NewRecorder()
	env.handler.ServeHTTP(expiredRec, httptest.NewRequest(http.MethodGet, "/oldlink", nil))
	if expiredRec.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone for expired link, got %d", expiredRec.Code)
	}

	missingRec := httptest.NewRecorder()
	env.handler.ServeHTTP(missingRec, httptest.NewRequest(http.MethodGet, "/doesnotexist", nil))
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found (no panic!), got %d", missingRec.Code)
	}
}

func TestValidationSecurityCORSAndRateLimit(t *testing.T) {
	env := newTestEnv(t, nil, 1, 2)

	// Reject dangerous scheme
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/links", strings.NewReader(`{"original_url":"javascript:alert(1)"}`))
	badRec := httptest.NewRecorder()
	env.handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for javascript: scheme, got %d", badRec.Code)
	}

	// CORS allowed preflight
	optAllowed := httptest.NewRequest(http.MethodOptions, "/api/v1/links", nil)
	optAllowed.Header.Set("Origin", "https://app.example.com")
	optAllowedRec := httptest.NewRecorder()
	env.handler.ServeHTTP(optAllowedRec, optAllowed)
	if optAllowedRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for allowed CORS preflight, got %d", optAllowedRec.Code)
	}
	if got := optAllowedRec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("unexpected ACAO header: %q", got)
	}

	// CORS disallowed preflight -> 403
	optBlocked := httptest.NewRequest(http.MethodOptions, "/api/v1/links", nil)
	optBlocked.Header.Set("Origin", "https://evil.attacker.test")
	optBlockedRec := httptest.NewRecorder()
	env.handler.ServeHTTP(optBlockedRec, optBlocked)
	if optBlockedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed CORS origin, got %d", optBlockedRec.Code)
	}

	// Rate limit triggers 429 once burst is exhausted (from same IP)
	hit429 := false
	for i := 0; i < 6; i++ {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/links", nil)
		r.RemoteAddr = "203.0.113.42:12345"
		w := httptest.NewRecorder()
		env.handler.ServeHTTP(w, r)
		if w.Code == http.StatusTooManyRequests {
			hit429 = true
			if w.Header().Get("Retry-After") == "" {
				t.Fatal("expected Retry-After header on 429")
			}
			break
		}
	}
	if !hit429 {
		t.Fatal("expected per-IP rate limiter to return 429 Too Many Requests")
	}

	// Health endpoint bypasses rate limiter
	healthReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	healthReq.RemoteAddr = "203.0.113.42:12345"
	healthRec := httptest.NewRecorder()
	env.handler.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("expected /health to bypass rate limiter and return 200, got %d", healthRec.Code)
	}
}

func TestOperationalEndpointsAndConcurrentSafety(t *testing.T) {
	env := newTestEnv(t, nil, 0, 0)

	for _, path := range []string{"/health", "/ready", "/openapi.yaml", "/docs", "/api/v1/metrics", "/"} {
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", path, rec.Code)
		}
		if rec.Header().Get("X-Request-Id") == "" {
			t.Fatalf("GET %s missing X-Request-Id header", path)
		}
	}

	// Run 40 concurrent goroutines creating and resolving links under -race
	var wg sync.WaitGroup
	for g := 0; g < 40; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]any{
				"original_url": "https://example.org/concurrent",
			})
			rec := httptest.NewRecorder()
			env.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(payload)))
			if rec.Code != http.StatusCreated {
				t.Errorf("goroutine %d create failed: %d", id, rec.Code)
				return
			}
			var l domain.Link
			if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
				t.Errorf("goroutine %d decode failed: %v", id, err)
				return
			}
			rRec := httptest.NewRecorder()
			env.handler.ServeHTTP(rRec, httptest.NewRequest(http.MethodGet, "/"+l.Code, nil))
			if rRec.Code != http.StatusFound {
				t.Errorf("goroutine %d redirect failed: %d", id, rRec.Code)
			}
		}(g)
	}
	wg.Wait()
}

func BenchmarkRedirectHotCache(b *testing.B) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := store.NewMemoryRepository()
	memCache := cache.NewMemoryCache()
	worker := analytics.NewWorker(repo, logger, 65536, 500, 100*time.Millisecond)
	defer worker.Stop(context.Background())

	svc := service.NewShortenerService(
		repo,
		memCache,
		worker,
		domain.NewCryptoBase62Generator(),
		domain.NewURLValidator("http://short.local", false),
		logger,
		"http://short.local",
		10*time.Minute,
	)
	link, err := svc.Create(context.Background(), domain.CreateLinkInput{
		OriginalURL: "https://go.dev/doc/effective_go",
		CustomAlias: "bench-go",
	})
	if err != nil {
		b.Fatal(err)
	}

	router := httpapi.NewRouter(svc, logger, nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/"+link.Code, nil)

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusFound {
				b.Fatalf("expected 302, got %d", rec.Code)
			}
		}
	})
}
