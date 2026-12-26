# gopulse-jobs

Scheduler e worker pool de jobs em Go, com fila em SQLite (WAL), retry com exponential backoff + jitter, dead-letter queue e graceful shutdown.

## Execução

```bash
go mod tidy
go test -race -count=1 ./...
go run ./cmd/gopulse
```

Com Docker:

```bash
docker build -t gopulse-jobs .
docker run -p 8080:8080 -v gopulse-data:/data gopulse-jobs
```

Use `docker stop -t` com valor maior que `SHUTDOWN_TIMEOUT`.

| Variável | Padrão | Descrição |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Endereço HTTP |
| `DB_PATH` | `gopulse.db` | Arquivo SQLite |
| `WORKER_CONCURRENCY` | `4` | Jobs simultâneos |
| `POLL_INTERVAL` | `500ms` | Intervalo de polling de jobs com `run_at` futuro |
| `LEASE_DURATION` | `5m` | Lease do job; expirado, outro worker pode reivindicá-lo |
| `BACKOFF_BASE` / `BACKOFF_MAX` | `1s` / `5m` | Limites do backoff |
| `SHUTDOWN_TIMEOUT` | `30s` | Espera por jobs em execução antes de liberá-los |
| `WEBHOOK_TIMEOUT` | `10s` | Tempo máximo de um `http_webhook`. Mantenha abaixo de `LEASE_DURATION` |

## Interface web

Com o servidor no ar, abra <http://localhost:8080/>. Dá para acompanhar jobs e métricas ao vivo, enfileirar, ver tentativas, cancelar e reenfileirar os que foram para a DLQ. A interface vai embutida no binário.

Não há autenticação, nem na API nem na interface: não exponha a porta fora de uma rede confiável.

## Exemplos com curl

Enfileirar um webhook agendado, com idempotência:

```bash
curl -s -X POST localhost:8080/api/v1/jobs \
  -H 'Content-Type: application/json' \
  -d '{"type":"http_webhook","payload":{"url":"https://example.com/hook","body":{"ok":true}},
       "maxRetries":5,"runAt":"2030-01-01T00:00:00Z","idempotencyKey":"pedido-42"}'
```

Repetir a mesma chamada devolve `200` com o mesmo job, sem criar duplicata.

Consultar um job (inclui histórico de tentativas):

```bash
curl -s localhost:8080/api/v1/jobs/<ID>
```

Listar com filtros e paginação:

```bash
curl -s 'localhost:8080/api/v1/jobs?status=dead&type=fail_demo&limit=20&offset=0'
```

Reenfileirar da DLQ (`dead` → `pending`, com novo ciclo de retries):

```bash
curl -s -X POST localhost:8080/api/v1/jobs/<ID>/retry
```

Cancelar um job `pending` ou `failed`:

```bash
curl -s -X DELETE localhost:8080/api/v1/jobs/<ID>
```

Job de demonstração que falha e vai para a DLQ:

```bash
curl -s -X POST localhost:8080/api/v1/jobs \
  -H 'Content-Type: application/json' -d '{"type":"fail_demo","maxRetries":2}'
```

Health e métricas:

```bash
curl -s localhost:8080/healthz
curl -s localhost:8080/metrics
```

## Semântica

- **Status:** `pending` (aguarda), `running`, `failed` (falhou, aguarda retry), `succeeded`, `dead` (DLQ), `cancelled`.
- **Retries:** `maxRetries` é o número de tentativas *após* a primeira. Erro `Permanent` vai direto para `dead`.
- **Shutdown:** `SIGINT`/`SIGTERM` rejeita novos jobs (`503`), espera até `SHUTDOWN_TIMEOUT` e depois cancela o contexto dos handlers. Jobs interrompidos voltam a `pending` sem consumir tentativa.

## Limitações conhecidas

- Processo único: a fila é consistente para uma instância. Várias instâncias sobre o mesmo arquivo SQLite não são suportadas.
- O `http_webhook` aceita qualquer URL http(s). Em produção, restrinja destinos internos (SSRF) com allowlist.
- Handlers que ignoram `ctx.Done()` não são interrompidos; o shutdown apenas deixa de esperá-los.
