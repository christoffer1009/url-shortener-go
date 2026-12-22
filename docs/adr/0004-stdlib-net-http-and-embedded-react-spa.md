# ADR 0004: `net/http` padrão do Go + UI React/TypeScript embutida via `embed.FS`

- **Status:** Aceita
- **Data:** 2026-12-19

## Contexto
A versão de 2024 usava `gin-gonic/gin v1.9.0` no back-end e mantinha um repositório separado (`url-shortener-react`) com `localhost:8080` hardcoded e sem CORS configurado, quebrando a integração local.

## Decisão
1. **Substituir Gin pela biblioteca padrão `net/http`** (aproveitando o roteamento por método e parâmetros de caminho `GET /api/v1/links/{code}` introduzido no Go 1.22+), combinada com `log/slog` nativo e middlewares explícitos (`Recover`, `RequestID`, `Logger`, `CORS`, `RateLimit`, `SecurityHeaders`).
2. **Embutir a UI React 19 + TypeScript + Tailwind CSS v4** diretamente no binário Go via **`//go:embed all:dist`** (`internal/webui`), compilada em build multi-stage (`node:22-alpine` → `golang:1.26-alpine` → `gcr.io/distroless/static-debian12:nonroot`).

## Alternativas consideradas
- **Manter Gin ou Chi + SPA separada em Nginx:** adiciona dependências e dois deploys/origens distintas para um projeto de portfólio autocontido.

## Consequências
- **Positivas:** binário estático único (~15 MB em imagem `distroless:nonroot`), zero drift de CORS/host entre UI e API, apenas 4 dependências diretas no `go.mod` (`pgx/v5`, `go-redis/v9`, `x/time`, `go-qrcode`) e experiência completa em um único `docker compose up --build`.
- **Negativas:** mudanças de UI exigem rebuild do passo Vite (`make build`), mitigado em dev pelo proxy do Vite (`web/vite.config.ts`) apontando para `:8080`.
