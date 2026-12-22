package httpapi

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/christoffer1009/url-shortener-go/internal/domain"
	"github.com/christoffer1009/url-shortener-go/internal/service"
)

//go:embed openapi.yaml
var openAPISpec []byte

const maxRequestBodyBytes = 16 * 1024 // 16 KiB

// Handler wires HTTP endpoints using Go's standard net/http ServeMux.
type Handler struct {
	svc    *service.ShortenerService
	logger *slog.Logger
	uiFS   fs.FS
}

// NewRouter creates the complete HTTP handler chain with middlewares and embedded UI.
func NewRouter(
	svc *service.ShortenerService,
	logger *slog.Logger,
	uiFS fs.FS,
	corsOrigins []string,
	rateLimiter *RateLimiter,
) http.Handler {
	h := &Handler{
		svc:    svc,
		logger: logger,
		uiFS:   uiFS,
	}

	mux := http.NewServeMux()

	// Operational endpoints
	mux.HandleFunc("GET /health", h.handleHealth)
	mux.HandleFunc("GET /ready", h.handleReady)
	mux.HandleFunc("GET /openapi.yaml", h.handleOpenAPISpec)
	mux.HandleFunc("GET /docs", h.handleDocs)

	// REST API v1
	mux.HandleFunc("POST /api/v1/links", h.handleCreateLink)
	mux.HandleFunc("GET /api/v1/links", h.handleListLinks)
	mux.HandleFunc("GET /api/v1/links/{code}", h.handleGetLink)
	mux.HandleFunc("DELETE /api/v1/links/{code}", h.handleDeleteLink)
	mux.HandleFunc("GET /api/v1/links/{code}/stats", h.handleGetStats)
	mux.HandleFunc("GET /api/v1/links/{code}/qr", h.handleGetQR)
	mux.HandleFunc("GET /api/v1/metrics", h.handleMetrics)

	// Embedded SPA & static assets
	mux.HandleFunc("GET /{$}", h.handleIndex)
	if uiFS != nil {
		fileServer := http.FileServer(http.FS(uiFS))
		mux.Handle("GET /assets/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			fileServer.ServeHTTP(w, r)
		}))
		mux.Handle("GET /favicon.svg", fileServer)
	}

	// Short URL redirect handler (single-segment path)
	mux.HandleFunc("GET /{code}", h.handleRedirect)

	var handler http.Handler = mux
	if rateLimiter != nil {
		handler = rateLimiter.Middleware(handler)
	}
	handler = CORSMiddleware(corsOrigins)(handler)
	handler = SecurityHeadersMiddleware(handler)
	handler = LoggingMiddleware(logger)(handler)
	handler = RecoverMiddleware(logger)(handler)
	handler = RequestIDMiddleware(handler)
	return handler
}

type createLinkRequest struct {
	OriginalURL    string `json:"original_url"`
	CustomAlias    string `json:"custom_alias,omitempty"`
	Title          string `json:"title,omitempty"`
	ExpiresInHours *int   `json:"expires_in_hours,omitempty"`
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"service":   "url-shortener-go",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) handleReady(w http.ResponseWriter, r *http.Request) {
	checks, err := h.svc.Ready(r.Context())
	status := http.StatusOK
	overall := "ready"
	if err != nil {
		status = http.StatusServiceUnavailable
		overall = "degraded"
	}
	writeJSON(w, status, map[string]any{
		"status": overall,
		"checks": checks,
	})
}

func (h *Handler) handleOpenAPISpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openAPISpec)
}

func (h *Handler) handleDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, docsHTML)
}

func (h *Handler) handleCreateLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req createLinkRequest
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, r, http.StatusBadRequest, "invalid_json", "malformed JSON request body: "+err.Error())
		return
	}

	var expiresIn *time.Duration
	if req.ExpiresInHours != nil {
		if *req.ExpiresInHours < 1 || *req.ExpiresInHours > 8760 {
			writeJSONError(w, r, http.StatusBadRequest, "invalid_expiration", "expires_in_hours must be between 1 and 8760 (1 year)")
			return
		}
		d := time.Duration(*req.ExpiresInHours) * time.Hour
		expiresIn = &d
	}

	link, err := h.svc.Create(r.Context(), domain.CreateLinkInput{
		OriginalURL: req.OriginalURL,
		CustomAlias: req.CustomAlias,
		Title:       req.Title,
		ExpiresIn:   expiresIn,
	})
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, link)
}

func (h *Handler) handleListLinks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	res, err := h.svc.List(r.Context(), domain.ListLinksQuery{
		Search: strings.TrimSpace(q.Get("q")),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleGetLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	link, err := h.svc.GetByCode(r.Context(), code)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, link)
}

func (h *Handler) handleDeleteLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if err := h.svc.Delete(r.Context(), code); err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleGetStats(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	stats, err := h.svc.GetStats(r.Context(), code, days)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *Handler) handleGetQR(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	link, err := h.svc.GetByCode(r.Context(), code)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}

	svg, err := RenderQRSVG(link.ShortURL)
	if err != nil {
		h.logger.Error("qr generation failed", "code", code, "error", err)
		writeJSONError(w, r, http.StatusInternalServerError, "qr_failed", "unable to render QR code")
		return
	}

	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, svg)
}

func (h *Handler) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.Metrics())
}

func (h *Handler) handleRedirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if code == "" || code == "favicon.ico" || code == "robots.txt" {
		http.NotFound(w, r)
		return
	}

	target, err := h.svc.Resolve(r.Context(), code, r.Referer(), r.UserAgent())
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}

	// Prevent browser caching of 302 so click analytics remain accurate.
	w.Header().Set("Cache-Control", "private, no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (h *Handler) handleIndex(w http.ResponseWriter, r *http.Request) {
	if h.uiFS == nil {
		writeJSON(w, http.StatusOK, map[string]string{
			"service": "url-shortener-go",
			"docs":    "/docs",
			"openapi": "/openapi.yaml",
		})
		return
	}

	data, err := fs.ReadFile(h.uiFS, "index.html")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			writeJSON(w, http.StatusOK, map[string]string{
				"service": "url-shortener-go",
				"docs":    "/docs",
				"openapi": "/openapi.yaml",
			})
			return
		}
		writeJSONError(w, r, http.StatusInternalServerError, "ui_missing", "embedded UI index.html not found")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidURL):
		writeJSONError(w, r, http.StatusBadRequest, "invalid_url", err.Error())
	case errors.Is(err, domain.ErrInvalidAlias):
		writeJSONError(w, r, http.StatusBadRequest, "invalid_alias", err.Error())
	case errors.Is(err, domain.ErrReservedAlias):
		writeJSONError(w, r, http.StatusBadRequest, "reserved_alias", err.Error())
	case errors.Is(err, domain.ErrCodeConflict):
		writeJSONError(w, r, http.StatusConflict, "code_conflict", "short code or custom alias is already in use")
	case errors.Is(err, domain.ErrNotFound):
		writeJSONError(w, r, http.StatusNotFound, "not_found", "short link not found")
	case errors.Is(err, domain.ErrExpired):
		writeJSONError(w, r, http.StatusGone, "link_expired", "this short link has expired")
	default:
		h.logger.Error("unhandled error in api", "request_id", RequestIDFromContext(r.Context()), "error", err)
		writeJSONError(w, r, http.StatusInternalServerError, "internal_error", "unexpected server error")
	}
}

const docsHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>ShortLink API Docs — OpenAPI 3.1</title>
  <style>
    body { margin: 0; font-family: ui-sans-serif, system-ui, -apple-system, sans-serif; background: #09090b; color: #f4f4f5; }
    header { padding: 1.25rem 2rem; border-bottom: 1px solid #27272a; display: flex; justify-content: space-between; align-items: center; }
    header a { color: #38bdf8; text-decoration: none; font-size: 0.9rem; }
    main { max-width: 960px; margin: 2rem auto; padding: 0 1.5rem 3rem; }
    .endpoint { border: 1px solid #27272a; border-radius: 10px; padding: 1rem 1.25rem; margin-bottom: 1rem; background: #18181b; }
    .badge { display: inline-block; padding: 0.2rem 0.55rem; border-radius: 6px; font-weight: 700; font-size: 0.75rem; margin-right: 0.6rem; font-family: ui-monospace, monospace; }
    .GET { background: #0c4a6e; color: #7dd3fc; }
    .POST { background: #14532d; color: #86efac; }
    .DELETE { background: #7f1d1d; color: #fca5a5; }
    code { font-family: ui-monospace, SFMono-Regular, monospace; font-size: 0.9rem; color: #e4e4e7; }
    p { color: #a1a1aa; margin: 0.5rem 0 0; font-size: 0.9rem; }
    pre { background: #09090b; border: 1px solid #27272a; padding: 0.9rem; border-radius: 8px; overflow-x: auto; font-size: 0.82rem; }
  </style>
</head>
<body>
  <header>
    <div><strong>ShortLink API v1</strong> · Go + PostgreSQL 16 + Redis 7</div>
    <div style="display:flex;gap:1.25rem;">
      <a href="/openapi.yaml">Download openapi.yaml</a>
      <a href="/">Open Web UI &rarr;</a>
    </div>
  </header>
  <main>
    <div class="endpoint"><span class="badge POST">POST</span><code>/api/v1/links</code><p>Shorten a URL with optional <code>custom_alias</code>, <code>title</code>, and <code>expires_in_hours</code> (1–8760). Returns <code>201 Created</code>.</p><pre>{"original_url":"https://go.dev/doc/effective_go","custom_alias":"go-guide","expires_in_hours":168}</pre></div>
    <div class="endpoint"><span class="badge GET">GET</span><code>/api/v1/links?q=&amp;limit=25&amp;offset=0</code><p>List shortened links with search filter and KPI totals (active, expired, total clicks).</p></div>
    <div class="endpoint"><span class="badge GET">GET</span><code>/{code}</code><p>Cache-aside redirect (<code>302 Found</code>) with non-blocking click tracking. Returns <code>404</code> if missing or <code>410 Gone</code> if expired.</p></div>
    <div class="endpoint"><span class="badge GET">GET</span><code>/api/v1/links/{code}/stats?days=14</code><p>14-day daily click histogram and top normalized referrers.</p></div>
    <div class="endpoint"><span class="badge GET">GET</span><code>/api/v1/links/{code}/qr</code><p>Returns a crisp scalable <code>image/svg+xml</code> QR code for the short URL.</p></div>
    <div class="endpoint"><span class="badge DELETE">DELETE</span><code>/api/v1/links/{code}</code><p>Deletes link from PostgreSQL and immediately evicts its key from Redis.</p></div>
    <div class="endpoint"><span class="badge GET">GET</span><code>/api/v1/metrics</code><p>Runtime cache hit ratio, redirects total, and async click batch worker depth/flushes.</p></div>
    <div class="endpoint"><span class="badge GET">GET</span><code>/health</code> &amp; <code>/ready</code><p>Liveness and dependency readiness probes (database + cache ping).</p></div>
  </main>
</body>
</html>`
