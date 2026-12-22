# ADR 0002: PostgreSQL 16 como fonte da verdade + Redis 7 em Cache-Aside

- **Status:** Aceita
- **Data:** 2026-12-19

## Contexto
A versão de 2024 armazenava links apenas no Redis com TTL fixo de 6 horas (`CacheDuration = 6 * time.Hour`). Qualquer link sumia silenciosamente após 6 horas ou após reinício sem persistência, e um cache miss gerava `panic(...)` derrubando a requisição com HTTP 500.

## Decisão
Adotar **PostgreSQL 16** (`pgx/v5/pgxpool`) como fonte durável da verdade (links, expiração opcional, histórico de cliques e integridade via `UNIQUE (code)`) e **Redis 7** (`redis/go-redis/v9`) exclusivamente como camada **cache-aside** para o caminho quente de leitura (`GET /{code}`):

1. Na criação (`POST /api/v1/links`), persiste primeiro no PostgreSQL e aquece o Redis com `TTL = min(CACHE_TTL, expires_at - now)`.
2. No redirect (`GET /{code}`), lê primeiro no Redis; em miss (ou se o Redis estiver indisponível), busca no PostgreSQL, valida `expires_at` (`410 Gone`), repopula o cache e responde `302 Found`.
3. Na exclusão (`DELETE /api/v1/links/{code}`), remove do PostgreSQL e invalida imediatamente a chave no Redis.

## Alternativas consideradas
- **Somente Redis com AOF/RDB:** dificulta consultas analíticas (`GROUP BY` por dia/referrer), buscas paginadas e garantias relacionais.
- **Somente PostgreSQL sem cache:** sobrecarrega o banco relacional em cenários *read-heavy* (proporção típica 100:1 de redirects para criações).

## Consequências
- **Positivas:** durabilidade real, expiração sob controle do usuário, latência de sub-milissegundo em cache hit, degradação graciosa se o Redis oscilar e driver em memória (`STORAGE_DRIVER=memory`) para testes rápidos com `-race`.
- **Negativas:** exige invalidação explícita no `DELETE` e gerenciamento de dois serviços de infraestrutura em produção (cobertos por healthchecks no `docker-compose.yml` e testados juntos no CI).
