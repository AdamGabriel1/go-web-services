# go-web-services

Serviços web e ferramentas de backend escritos em Go, usando sobretudo a biblioteca padrão. Cada pasta é um projeto independente, com seu próprio `go.mod`, e o histórico de cada um foi preservado neste repositório.

## Projetos

| Pasta | O que faz |
|---|---|
| [`api-forge`](./api-forge) | CLI que gera a estrutura inicial de um backend a partir de templates versionados, com TUI |
| [`diario-estudo`](./diario-estudo) | Diário de estudos com sequência de dias, total de minutos por tag e exportação em Markdown |
| [`guaranalink`](./guaranalink) | Encurtador de URLs com contagem de cliques e expiração, usável como API HTTP ou pela linha de comando |
| [`guaranazal`](./guaranazal) | Marketplace de serviços locais, pensado para cidades pequenas como Maués (AM) |
| [`portaria`](./portaria) | Gateway de API com roteamento por prefixo, limite de requisições por cliente e chaves de API |

## Como usar

Entre na pasta do projeto e siga o README dele, que descreve a instalação e o uso.

## Testes

```bash
cd <projeto>
go test ./...
```

## Licença

Nem todos os projetos declaram licença. Veja o arquivo `LICENSE` de cada pasta, quando existir.
