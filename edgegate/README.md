# edgegate

Proxy reverso HTTP em Go com round-robin/least-connections, rate limiting por IP ou `X-API-Key`, circuit breaker, health checks ativos, hot reload e logs estruturados.

## Requisitos
- Go 1.22+

## Instalação e testes
```bash
go mod tidy          # gera o go.sum
go vet ./...
go test -race -count=1 ./...
```

## Teste local com upstreams mock
Em terminais separados:
```bash
go run ./cmd/mockupstream -addr :9001 -name up1
go run ./cmd/mockupstream -addr :9002 -name up2
go run ./cmd/mockupstream -addr :9003 -name up3 -delay 3s
go run ./cmd/mockupstream -addr :9004 -name legacy
go run ./cmd/edgegate -config config.example.json
```

Cenários:
```bash
curl -i localhost:8080/api/v1/teste                  # round-robin entre 9001–9003
curl -i -H "X-API-Key: abc" localhost:8080/legacy/x  # limite próprio da chave
curl -i localhost:8080/api/v1/x                      # 429 após o burst
curl "localhost:9001/_mock/health?ok=0"              # 9001 falha no /healthz e sai do pool
curl "localhost:9001/_mock/health?ok=1"              # volta ao pool
```
Para testar o circuit breaker, suba um mock com `-status 500`. Após 3 falhas o circuito abre e o gateway responde 503 durante o cooldown de 10s.

## Endpoints internos
- `GET /_health`: liveness.
- `GET /_status`: JSON com rotas, upstreams, estado do circuito e latências p50/p95/p99.
- `GET /_metrics`: métricas em texto no formato Prometheus.

## Interface web

Abra <http://localhost:8080/_ui/> para ver tráfego, latência, saúde e circuito de cada upstream, e enviar requisições de teste pelo gateway. O gráfico é montado no navegador desde que a página abre. A configuração continua sendo só pelo arquivo.

Sem `auth` (veja abaixo), `/_ui/` e `/_status` ficam abertos: bloqueie `/_*` na borda se o gateway for público.

## Configuração
Veja `config.example.json`. Durações são strings (`"5s"`, `"250ms"`). Campos desconhecidos são erro.

Recarga automática: o arquivo é verificado a cada 2s. Rotas, upstreams, circuit breaker e rate limit são aplicados sem derrubar conexões. Upstreams mantêm saúde e estado do circuito enquanto continuam na configuração. `listen`, `timeouts` e `health` exigem reinício.

## Login e uma porta por rota

`"auth": {"enabled": true}` exige login em tudo, menos em `/_health`. A senha vem de `EDGEGATE_PASSWORD`
(12+ caracteres). Para scripts, defina `EDGEGATE_API_KEY` (24+) e envie-a no cabeçalho `X-API-Key`.
Opções: `password_env`, `api_key_env`, `session_ttl` (12h) e `secure_cookie` (ligue atrás de HTTPS).
Reiniciar o gateway encerra as sessões. Os upstreams devem ouvir só em endereço local, senão o login é contornável.

Uma rota com `"listen": "127.0.0.1:8081"` ganha uma porta própria, e a sessão vale para todas. Portas novas
exigem reiniciar. `"monitor_url"` aponta para o painel do netprobe e completa a tela **Serviços** (`/_ui/`).

## Docker
```bash
docker build -t edgegate .
docker run -p 8080:8080 -v "$PWD/config.json:/etc/edgegate/config.json:ro" edgegate
```
Dentro do container, `127.0.0.1` aponta para o próprio container. Use `host.docker.internal` ou uma rede do compose nos upstreams.

## Limitações conhecidas
- Configuração apenas em JSON. YAML exigiria `gopkg.in/yaml.v3`.
- Watch é por polling, sem `fsnotify`.
- A chave de API é tratada como identificador. Quem gera chaves novas a cada requisição contorna o limite por IP.
- Não há retry automático: falhas voltam ao cliente como 502/504.
