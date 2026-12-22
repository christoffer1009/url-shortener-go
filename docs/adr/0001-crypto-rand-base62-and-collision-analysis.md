# ADR 0001: `crypto/rand` Base62 com retry no banco no lugar de SHA-256 truncado

- **Status:** Aceita
- **Data:** 2026-12-19

## Contexto
Na versão original de 2024 (`shortener/short_url_generator.go`), o código curto era gerado de forma determinística aplicando `SHA-256(url)` → `big.Int.Uint64()` → string decimal ASCII → `Base58(ascii)` → `[:8]`.

Ao simular esse algoritmo em escala real, constatou-se uma taxa massiva de colisões (**~154 colisões em 10 mil URLs e ~13.573 em 100 mil URLs, ~13,6%**) porque os bytes ASCII de dígitos decimais (`'0'..'9'`) ocupam apenas 10 dos 256 valores possíveis por byte, concentrando os primeiros 8 caracteres Base58 em um espaço minúsculo — agravado pelo `SET` incondicional no Redis que sobrescrevia links antigos silenciosamente. Além disso, hashes determinísticos permitem inferir se uma URL já foi encurtada antes.

## Decisão
Substituir o algoritmo por geração aleatória criptográfica (**`crypto/rand.Int`**) sobre o alfabeto **Base62** (`[0-9A-Za-z]`) com **7 caracteres** ($62^7 \approx 3{,}52 \times 10^{12}$ combinações), protegida por **constraint `UNIQUE (code)` no PostgreSQL** e até 5 tentativas automáticas de retry em caso de conflito (`SQLSTATE 23505`).

## Alternativas consideradas
- **Auto-increment `BIGSERIAL` codificado em Base62:** zero colisão, mas expõe o volume total de links e permite enumeração sequencial trivial (`/1`, `/2`, `/3`).
- **SHA-256 completo em Base62 (sem passar por decimal ASCII):** reduz colisões, porém mantém o vazamento de privacidade do determinismo e ainda exige desambiguação para colisões/expiração por usuário.

## Consequências
- **Positivas:** zero viés de módulo (*rejection sampling* via `crypto/rand.Int`), códigos imprevisíveis, sem enumeração sequencial e unicidade garantida atomicamente pelo banco.
- **Negativas:** exige retry no serviço (raríssimo na prática: para 1 milhão de links, a probabilidade de colisão em um sorteio é ~0,000028%) e não deduplica automaticamente a mesma URL destino (comportamento desejado para analytics e expirações independentes).
