# ShortLink — URL Shortener (Go + PostgreSQL 16 + Redis 7)

Encurtador de URLs de alta vazão reconstruído em **Go idiomático (stdlib `net/http` + `log/slog`)**, **PostgreSQL 16 (`pgx/v5`)**, **Redis 7 (`go-redis/v9`)** e **UI React 19 + TypeScript + Tailwind CSS v4** embutida no binário estático via `embed.FS` — focado em **system design mensurável**, **concorrência segura (`-race`)**, **cache-aside** e **proteção contra abuso**.

---

## Showcase

### Dashboard (Light & Dark Mode — embutido via `embed.FS` no binário Go)
![Dashboard em Light Mode](docs/screenshots/dashboard-light.png)
![Dashboard em Dark Mode](docs/screenshots/dashboard-dark.png)

### Analytics de cliques (14 dias + Referrers) e QR Code SVG gerado no servidor
![Modal de analytics com histograma de 14 dias e referrers](docs/screenshots/analytics-modal.png)
![Modal de QR Code SVG gerado pelo servidor Go](docs/screenshots/qr-modal.png)

---

## Arquitetura e fluxo (resumo)

```mermaid
flowchart TB
    Browser["UI React 19 + TS (embed.FS) / Clientes API"] -->|"HTTP"| MW["Middlewares (RequestID · Recover · slog · Security · CORS · RateLimit)"]
    MW --> Mux["stdlib net/http ServeMux (API v1 · OpenAPI · QR SVG · /{code})"]
    Mux --> Svc["ShortenerService (Validator · crypto/rand Base62 · Cache-Aside)"]
    Svc -->|"1. Cache hit (302 sub-ms)"| Redis[("Redis 7 (Cache-Aside)")]
    Svc -->|"2. Fonte da verdade / UNIQUE"| PG[("PostgreSQL 16 (pgxpool)")]
    Svc -->|"3. Non-blocking enqueue"| Worker["Async Click Worker (buffered chan + batch tx)"]
    Worker -->|"pgx.Batch a cada 500ms / 100 eventos"| PG
```

### Fluxo quente de redirect (`GET /{code}`)

```mermaid
sequenceDiagram
    actor User as Visitante
    participant API as Go HTTP (/{code})
    participant Cache as Redis 7
    participant DB as PostgreSQL 16
    participant Worker as Click Worker (goroutine)

    User->>API: GET /go-docs
    API->>Cache: GET shortlink:v1:go-docs
    alt Cache Hit
        Cache-->>API: {original_url, expires_at}
    else Cache Miss
        API->>DB: SELECT ... WHERE code = 'go-docs'
        DB-->>API: Link (valida expires_at -> 410 se expirado)
        API->>Cache: SET TTL=min(15m, expires_at-now)
    end
    API--)Worker: Enqueue(ClickEvent) [não-bloqueante]
    API-->>User: 302 Found (Location + Cache-Control: private, no-store)
    Note over Worker,DB: Flush em lote (pgx.Batch) fora do caminho HTTP
```

### Principais decisões e justificativas

| Decisão | Justificativa resumida | Referência |
|---|---|---|
| **`crypto/rand` Base62 (7 chars) + `UNIQUE` com retry** | Elimina o bug de colisão da v2024 (**155 colisões em 10 mil URLs / ~13,6% em 100 mil**), garante distribuição uniforme (*rejection sampling*) e evita enumeração sequencial. | [ADR 0001](docs/adr/0001-crypto-rand-base62-and-collision-analysis.md) |
| **PostgreSQL 16 + Redis 7 em Cache-Aside** | Substitui o TTL fixo de 6h somente em Redis por persistência real com expiração opcional, invalidação no `DELETE` e degradação graciosa se o cache falhar. | [ADR 0002](docs/adr/0002-postgres-source-of-truth-and-redis-cache-aside.md) |
| **Worker assíncrono de cliques em lote** | Mantém o redirect `302` livre de contenção de escrita no banco, grava em `pgx.Batch` e drena a fila no *graceful shutdown* (`SIGINT`/`SIGTERM`). | [ADR 0003](docs/adr/0003-async-buffered-click-analytics-and-graceful-shutdown.md) |
| **stdlib `net/http` + UI React em `embed.FS`** | Remove Gin e o drift de repositórios separados: apenas 4 deps diretas no `go.mod`, OpenAPI 3.1 embutida (`/docs`) e binário estático de ~14 MB (`distroless:nonroot`). | [ADR 0004](docs/adr/0004-stdlib-net-http-and-embedded-react-spa.md) |

---

## Benchmarks e prova de colisão (números reais medidos)

Medidos em Linux `amd64` (Intel Xeon Platinum 8581C, 4 vCPUs):

| Métrica | Resultado medido | Como reproduzir |
|---|---|---|
| **Algoritmo v2024 (SHA-256 → decimal → Base58[:8])** | **155 colisões em 10.000 URLs (1,55%)** · ~13,6% em 100k | `go test -v -run TestLegacy2024 ./internal/domain` |
| **Algoritmo v2026 (`crypto/rand` Base62, 7 chars)** | **0 colisões em 100.000 códigos** · qui-quadrado uniforme | `go test -v -run TestCryptoBase62 ./internal/domain` |
| **`BenchmarkCryptoBase62Generate-4`** | **1.144 ns/op** (~874k códigos/s · 336 B/op) | `make bench` |
| **`BenchmarkRedirectHotCache-4`** *(middleware completo + cache hit + async click + 302)* | **2.554 ns/op** (**~391k redirects/s** in-process · 2,4 KB/op) | `make bench` |
| **Binário estático final (Go + React UI embutida)** | **14 MB** (`CGO_ENABLED=0`, imagem `distroless:nonroot`) | `make build` |

---

## Como rodar localmente

### Opção 1 — Zero dependências externas (driver em memória + seed demo)

```bash
make build
make run
```

Acesse `http://localhost:8080` (UI React) ou `http://localhost:8080/docs` (documentação OpenAPI 3.1).

### Opção 2 — Stack completa via Docker Compose (PostgreSQL 16 + Redis 7)

```bash
docker compose up --build
```

### Teste de carga com Grafana k6

```bash
# Com o Docker Compose rodando:
docker compose --profile loadtest run --rm k6

# Ou com k6 instalado localmente:
k6 run -e BASE_URL=http://127.0.0.1:8080 loadtest/k6-redirect.js
```

---

## Qualidade, testes e CI

```bash
go vet ./...                                       # Análise estática Go
go test -race -count=1 -v ./...                    # Testes unitários, HTTP, CORS, rate limit e concorrência (-race)
make bench                                         # Benchmarks de Base62 e redirect em cache quente
npm --prefix web run typecheck && npm --prefix web run build
```

Pipeline em [`.github/workflows/ci.yml`](.github/workflows/ci.yml) executa dois jobs independentes:
1. **`go-and-web`**: TypeScript strict + Vite build + `go vet` + `go test -race` + build estático.
2. **`integration-postgres-redis`**: sobe containers reais **`postgres:16-alpine`** + **`redis:7-alpine`** e valida migrations, constraint `UNIQUE (23505)`, cache-aside, batch de cliques e invalidação de cache ponta a ponta.

---

## O que mudou em relação à versão original de 2024 (`main`)

| Problema na v2024 | Correção nesta versão (`remake/go-1.24`) |
|---|---|
| Colisões massivas (155 em 10k / ~13,6% em 100k) e `SET` sobrescrevendo links | `crypto/rand` Base62 (7 chars) sem viés + `UNIQUE (code)` no Postgres com retry |
| Links expiravam silenciosamente em 6h (só Redis); miss gerava `panic` → 500 | PostgreSQL 16 como fonte da verdade + expiração opcional (`410 Gone`) + `404` limpo |
| Zero validação de URL (open redirector `javascript:`/`file://`/loopback), sem CORS/rate limit | `URLValidator` estrito (HTTP/S, anti-loop, anti-IP privado), CORS allowlist e token bucket por IP (`429`) |
| `godotenv.Load(".env")` em toda requisição, `os.Exit(1)` no pacote, `REDIS_DB=urlshortener` | Config tipada carregada uma vez no boot, `log/slog` estruturado, `X-Request-Id` e *graceful shutdown* |
| Testes não compilavam e exigiam Redis real; `go-redis v6` e Go 1.20 EOL | Go 1.26, `pgx/v5`, `go-redis/v9`, suíte `-race`, teste de integração Postgres+Redis no CI e k6 |
| Front-end quebrado em outro repo com `localhost:8080` hardcoded | UI React 19 + TS + Tailwind v4 (Light/Dark, QR SVG, analytics 14 dias) embutida via `embed.FS` |
