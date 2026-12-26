# go-web-services

Serviços web e ferramentas de backend em Go. Cada pasta é um projeto independente, com o histórico de commits preservado.

## Projetos

| Pasta | O que faz | Como rodar (dentro da pasta) |
|---|---|---|
| [`api-forge`](./api-forge) | Gera a estrutura inicial de um backend a partir de templates | `go run . list` |
| [`diario-estudo`](./diario-estudo) | Diário de estudos com sequência de dias e minutos por tag | `make build`<br>`./diario-estudo` |
| [`edgegate`](./edgegate) | Proxy reverso com balanceamento, rate limit, circuit breaker e painel | `go run ./cmd/edgegate -config config.example.json` |
| [`gopulse-jobs`](./gopulse-jobs) | Fila e scheduler de jobs em SQLite, com retry, DLQ e interface web | `go run ./cmd/gopulse` |
| [`guaranalink`](./guaranalink) | Encurtador de URLs com contagem de cliques e expiração | `make build`<br>`./guaranalink listar` |
| [`guaranazal`](./guaranazal) | Marketplace de serviços locais para cidades pequenas como Maués (AM) | `make build`<br>`./guaranazal -addr :8080` |
| [`netprobe`](./netprobe) | Monitor de disponibilidade (HTTP, TCP, DNS e TLS) com alertas | `go run ./cmd/netprobe check https://exemplo.com` |
| [`portaria`](./portaria) | Gateway de API com rotas por prefixo, limite de requisições e chaves | `make build`<br>`./portaria -config portaria.json` |

O README de cada pasta traz os detalhes de instalação, uso e testes. Com Go instalado, também dá para instalar um projeto direto: `go install github.com/AdamGabriel1/go-web-services/<pasta>@latest` (em alguns, o programa fica em `<pasta>/cmd/<nome>`).

## Baixar só um projeto

```bash
git clone --filter=blob:none --sparse https://github.com/AdamGabriel1/go-web-services
cd go-web-services
git sparse-checkout set api-forge
```

Troque `api-forge` pela pasta que você quer.

## Licença

MIT. Veja [LICENSE](LICENSE).
