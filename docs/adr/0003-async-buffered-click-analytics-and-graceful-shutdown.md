# ADR 0003: Contagem assíncrona de cliques em lote com Graceful Shutdown

- **Status:** Aceita
- **Data:** 2026-12-19

## Contexto
No caminho crítico de um encurtador (`GET /{code}`), cada redirect precisa responder `302 Found` o mais rápido possível. Executar `UPDATE links SET clicks_count = clicks_count + 1` e `INSERT INTO click_events` de forma síncrona durante cada redirect criaria contenção de *row lock* no PostgreSQL para links virais (*hot keys*) e acoplaria a latência do redirect à latência de escrita do banco.

## Decisão
Desacoplar o registro de cliques do caminho HTTP por meio de um **worker concorrente em Go (`internal/analytics/worker.go`)**:
- O handler envia `domain.ClickEvent` para um canal com buffer (`chan domain.ClickEvent`) usando `select { case ch <- ev: default: dropped++ }` (não-bloqueante: sob pico extremo, prefere descartar telemetria a travar redirects).
- Uma goroutine dedicada agrupa eventos em lotes (`CLICK_BATCH_SIZE` ou `CLICK_FLUSH_INTERVAL`, o que ocorrer primeiro) e grava tudo em **uma única transação `pgx.Batch`** (agregando incrementos por código + inserindo `click_events` com guarda `WHERE EXISTS` para tolerar deleções concorrentes).
- No `SIGINT`/`SIGTERM`, o servidor HTTP encerra primeiro (`srv.Shutdown`) e só depois chama `worker.Stop(ctx)`, drenando os eventos pendentes no buffer antes de fechar o pool do PostgreSQL.

## Alternativas consideradas
- **Escrita síncrona no redirect:** simples, mas sofre com lock contention em links populares e dobra a latência p95.
- **Kafka / RabbitMQ:** adiciona complexidade operacional excessiva para um serviço de escopo enxuto.

## Consequências
- **Positivas:** redirects permanecem no caminho rápido de cache (sub-ms), reduz em até 100x o número de transações de escrita no Postgres e demonstra padrões idiomáticos de concorrência em Go (channels, backpressure e graceful shutdown).
- **Negativas:** consistência eventual de até `500ms` nos contadores de clique e perda potencial de eventos em memória caso o processo sofra `SIGKILL` abrupto.
