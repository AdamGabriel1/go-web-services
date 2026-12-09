# diario-estudo

Diário de estudos com registro de sessões, sequência de dias seguidos (streak), total de minutos por tag e exportação em Markdown.

Aplicação única em Go:

- **Backend:** `net/http` com roteamento por método, SQLite via `modernc.org/sqlite` (Go puro, sem CGO).
- **Interface:** página HTML/JavaScript puro, embutida no binário com `go:embed`. Funciona de qualquer pasta.

## Instalação e execução

```sh
make build
./diario-estudo -addr 127.0.0.1:8000 -db ~/diario.db
# abra http://127.0.0.1:8000
```

`Ctrl+C` encerra com desligamento gracioso (até 10 segundos para as requisições em andamento).

## Regras

- **Sequência (streak):** conta dias seguidos com pelo menos uma sessão. Se hoje ainda não tem sessão, a contagem parte de ontem, então a sequência não zera antes do fim do dia.
- **Tags:** minúsculas, sem `#`, sem espaço nem vírgula.
- **Totais:** somam os minutos por tag nos últimos 30 dias (ou no período informado).
- **Validação:** data `AAAA-MM-DD`, minutos entre 1 e 1440, tema obrigatório. Erros de regra respondem `400`.

## API

| Método | Rota | Descrição |
|---|---|---|
| GET | `/api/sessoes?de=&ate=` | Sessões do intervalo (padrão: últimos 30 dias) |
| POST | `/api/sessoes` | Cria: `{"data", "minutos", "tema", "tags", "nota"}` |
| PUT | `/api/sessoes/{id}` | Substitui os campos de uma sessão |
| DELETE | `/api/sessoes/{id}` | Remove (204). 404 se não existe |
| GET | `/api/resumo?de=&ate=` | `streak` (histórico todo), `totais` (período), `periodo` |
| GET | `/api/exportar?de=&ate=` | Markdown agrupado por dia, como download |

## Opções

| Opção | Padrão | Descrição |
|---|---|---|
| `-addr` | `127.0.0.1:8000` | Endereço de escuta |
| `-db` | `diario.db` | Arquivo SQLite (criado se não existir) |
| `-versao` | | Mostra a versão e sai |

## Desenvolvimento

```sh
make test
```

## Licença

MIT. Veja [LICENSE](LICENSE).
