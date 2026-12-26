# netprobe

Monitor leve de disponibilidade para HTTP/HTTPS, TCP, DNS e TLS. Mede latência por fase com `httptrace`, acompanha a validade dos certificados, guarda o histórico em SQLite e avisa por webhook. Binário único, sem CGO.

## Recursos

- **Sondagens:** HTTP/HTTPS (DNS, TCP connect, TLS handshake, TTFB e total), TCP (abertura de porta), DNS (resolução) e TLS (handshake e validade do certificado).
- **Monitor contínuo:** alvos em paralelo, cada um no seu intervalo, com encerramento gracioso (SIGINT/SIGTERM).
- **Anti-spam:** o alvo só vira `DOWN` após `failure_threshold` falhas seguidas. Ao voltar, envia `RESOLVED` com a duração da queda.
- **Certificados:** alerta uma vez por faixa de validade (padrão 30, 15 e 7 dias), inclusive quando já venceu.
- **Relatório:** uptime, média, p50, p95 e p99 e lista de incidentes.

## Instalação

Com Go 1.22 ou superior:

```bash
go mod tidy
go build -o netprobe ./cmd/netprobe
```

Com Docker:

```bash
docker build -t netprobe .
```

## Uso

```bash
# Sondagem única de uma URL (mostra cada fase e o certificado)
netprobe check https://www.exemplo.com

# Sondagem de porta TCP, saída em JSON
netprobe check --json --timeout 3s db.exemplo.com:5432

# Monitor contínuo
netprobe watch --config targets.example.json --log-level info

# Relatório das últimas 24 h (ou 168h para 7 dias)
netprobe report --since 24h
netprobe report --since 168h --json
```

As opções vêm antes do alvo. Os logs saem em JSON pelo `stderr` (`log/slog`).

`check` sai com código `1` quando o alvo falha, o que permite usá-lo em scripts.

Com container:

```bash
docker run -d --name netprobe \
  -v "$PWD/targets.json:/etc/netprobe/targets.json:ro" \
  -v netprobe-data:/data \
  netprobe watch --config /etc/netprobe/targets.json

docker run --rm -v netprobe-data:/data netprobe report --since 24h
```

No `targets.json` do contêiner, use `"database": "/data/netprobe.db"`.

## Interface web

```bash
netprobe watch --config targets.json --http 127.0.0.1:8090
```

Abra <http://127.0.0.1:8090/> para ver o estado dos alvos, histórico de disponibilidade e latência, relatório e incidentes, ou fazer uma sondagem avulsa. Sem `--http`, nada é servido.

Não há autenticação. Em um endereço fora do loopback o netprobe avisa no log e desliga a sondagem avulsa, para não virar um proxy para a rede interna.

## Configuração

O arquivo é JSON (veja `targets.example.json`). Chaves desconhecidas são erro, para pegar digitação errada.

Campos gerais:

| Campo | Padrão | Descrição |
|---|---|---|
| `database` | `netprobe.db` | Arquivo SQLite do histórico |
| `webhook` | (vazio) | URL que recebe os eventos por `POST`. Vazio desliga o envio |
| `queue` | (vazio) | URL do gopulse-jobs. O webhook vira um job com retry e DLQ; se a fila não aceitar, o envio é direto. Respostas 4xx (menos 429) vão direto para a DLQ |
| `minidb` | (vazio) | Arquivo do [minidb](../minidb) que recebe uma cópia de cada sondagem, na tabela `checks`. Exige o executável `minidb` no PATH ou em `MINIDB_BIN`. O arquivo fica travado enquanto o `watch` roda; consulte depois de parar |

Campos de cada alvo (`targets[]`):

| Campo | Padrão | Descrição |
|---|---|---|
| `name` | obrigatório | Nome único do alvo |
| `type` | obrigatório | `http`, `tcp`, `dns` ou `tls` |
| `target` | obrigatório | URL (`http`), `host:porta` (`tcp`, `tls`) ou nome (`dns`) |
| `interval` | `60s` | Intervalo entre sondagens (mínimo `1s`) |
| `timeout` | `5s` | Limite rígido da sondagem; precisa ser menor que `interval` |
| `failure_threshold` | `3` | Falhas seguidas para virar `DOWN` |
| `degraded_latency` | (vazio) | Sucesso acima deste tempo vira `DEGRADED` |
| `expect_status` | `200` | Status HTTP esperado (só `http`) |
| `cert_warn_days` | `[30, 15, 7]` | Faixas de alerta de validade (só `http` e `tls`) |

Durações aceitam strings do Go (`500ms`, `30s`, `5m`) ou número em nanossegundos.

## Webhook

Cada evento é enviado como `POST` com `Content-Type: application/json`. Qualquer resposta fora de `2xx` é registrada como erro nos logs.

| `event` | Quando | Campos extras |
|---|---|---|
| `DOWN` | `failure_threshold` falhas seguidas | `reason` com o erro |
| `DEGRADED` | Sucesso acima de `degraded_latency` | `reason` com a latência |
| `RESOLVED` | Volta ao normal | `incident` (`DOWN`, `DEGRADED` ou `CERT_EXPIRING`), `duration_seconds` |
| `CERT_EXPIRING` | Entrou em uma faixa de validade | `days_left` (negativo se já venceu) |

Exemplo de `DOWN`:

```json
{
  "target": "site-principal",
  "event": "DOWN",
  "at": "2026-12-21T16:00:00Z",
  "reason": "status 503, esperado 200"
}
```

Exemplo de `RESOLVED`:

```json
{
  "target": "site-principal",
  "event": "RESOLVED",
  "incident": "DOWN",
  "at": "2026-12-21T16:04:00Z",
  "reason": "recuperado",
  "duration_seconds": 240
}
```

Receptor mínimo em Python, para testar:

```python
from http.server import BaseHTTPRequestHandler, HTTPServer
import json

class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        print(json.dumps(json.loads(body), ensure_ascii=False))
        self.send_response(204)
        self.end_headers()

HTTPServer(("127.0.0.1", 8080), Handler).serve_forever()
```

Aponte `"webhook": "http://127.0.0.1:8080/"` para ver os eventos.

## Histórico e relatório

O esquema está em `internal/store/schema.sql`: `probe_results` (uma linha por sondagem) e `incidents` (início, fim e motivo). Os timestamps são Unix em milissegundos. O banco usa modo WAL.

- **Uptime:** sondagens bem-sucedidas dividido pelo total, no período.
- **Média e percentis:** calculados só sobre as sondagens bem-sucedidas, pelo método nearest-rank.

## Testes

```bash
go vet ./...
go test ./... -race -count=1
```

Os testes usam `httptest` e um listener TCP efêmero em `127.0.0.1`. O teste de `localhost` depende da resolução local.

## Limitações

- Sem YAML: só JSON.
- Sem `queue`, o webhook não tem retentativa: se o receptor estiver fora, o evento é perdido e fica só no log.
- Sem purge do histórico.
- Um resultado lento já coloca o alvo em `DEGRADED`.
- Sem `HEALTHCHECK` na imagem `distroless`.
