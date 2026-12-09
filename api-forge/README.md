# api-forge

`api-forge` is a single-binary CLI that scaffolds the initial structure of a
backend project from **versioned, embedded templates**. It supports:

- **Multi-stack**: Fastify (Node.js), Gin (Go), Spring Boot (Java, Maven), and
  the pattern extends to Express / .NET in the future.
- **Overlays**: features like `auth`, `db`, `ci`, `docker` are layered on top
  of a `base/` tree. Combinations are validated against a per-stack
  `manifest.yaml`.
- **Interactive mode** (Bubbletea) **and** flag-based mode (CI-friendly).
- **Post-generate hooks** declared in the manifest (e.g. `npm install`, `go
  mod tidy`, `./mvnw compile`).
- **Atomic generation**: the project is written into a sibling temp directory
  and `os.Rename`d into place; an interrupted run never leaves a partial tree.
- **Cross-platform single binary** (Linux/macOS/Windows, amd64/arm64) built
  with goreleaser. Templates are embedded via `//go:embed` so the binary never
  needs network access at runtime.

> Templates ship with the binary. There is no template registry, no template
> download step, and no way for `--var` to inject commands. Hooks are only
> ever sourced from the embedded manifests.

---

## Install

```bash
# go install (requires Go ≥ 1.22)
go install github.com/AdamGabriel1/api-forge@latest

# Homebrew (once the tap is published)
brew install AdamGabriel1/tap/api-forge

# Or download a prebuilt binary from the Releases page:
#   https://github.com/AdamGabriel1/api-forge/releases
```

Verify the install:

```bash
api-forge version
api-forge list
```

---

## Quickstart

### Flag mode (CI / automation)

```bash
api-forge new myapi --stack=fastify --docker
api-forge new myapi --stack=fastify --auth=jwt --db=postgres --docker --ci=github --no-hooks
```

### Interactive mode (default when stdin is a TTY and no flags are given)

```bash
api-forge new
```

The form walks you through name → stack → auth → db → docker → ci, shows a
preview of every file that will be created, and asks for final confirmation.
`Ctrl+C` / `Esc` cancels at any step without leaving any directory behind.

### Dry run

```bash
api-forge new myapi --stack=gin --auth=jwt --docker --dry-run
```

Prints the file tree and the hooks that *would* run, but does not touch disk.
Every line is prefixed with `[dry-run]` so it can be grepped in CI logs.

---

## Stacks and features

Run `api-forge list` to see the embedded stacks and their supported features
and variants. As of v0.1.0:

| Stack | Auth | DB | CI | Docker |
| --- | --- | --- | --- | --- |
| **fastify** | `jwt`, `oauth` | `postgres`, `mysql`, `sqlite` | `github`, `gitlab` | yes |
| **gin** | `jwt` | `postgres` | `github`, `gitlab` | yes |
| **spring** | `jwt` | `postgres` | `github`, `gitlab` | yes |

Cross-feature constraints are declared in each manifest and enforced before any
file is written. For example, the fastify manifest ships:

```yaml
validations:
  - id: oauth-requires-db
    expr: "auth == 'oauth' -> db != ''"
    message: "auth=oauth requires --db=<postgres|mysql|sqlite>"
```

So `api-forge new myapi --stack=fastify --auth=oauth` (without `--db`) exits
with code **2** (validation) and a message citing the rule.

---

## Flags

`api-forge new <name>` accepts:

| Flag | Description | Default |
| --- | --- | --- |
| `--stack` | One of the embedded stacks (required in non-interactive mode) | — |
| `--auth` | `jwt`, `oauth`, `none` | `none` |
| `--db` | `postgres`, `mysql`, `sqlite`, `none` | `none` |
| `--ci` | `github`, `gitlab`, `none` | `none` |
| `--docker` | Include Dockerfile + compose | `false` |
| `--out`, `-o` | Destination directory | `./<name>` |
| `--dry-run` | Print plan and hooks, write nothing | `false` |
| `--no-hooks` | Skip post-generate hooks | `false` |
| `--force` | Allow generating into a non-empty directory | `false` |
| `--force-overwrite` | Allow overwriting existing files (combine with `--force`) | `false` |
| `--yes` | Accept all confirmations; never start the TUI | `false` |
| `--var key=value` | Override additional placeholders (repeatable) | — |

Persistent flags accepted by every command: `--verbose` / `-v`, `--no-color`
(respects `NO_COLOR`).

### Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Generic error |
| `2` | Validation error (invalid name, unknown stack, cross-feature rule failure) |
| `3` | File / directory conflict (destination not empty without `--force`, overlay collision) |
| `4` | Hook failure (non-zero exit or timeout) |

---

## Adding a new stack

1. Create `templates/stacks/<your-stack>/manifest.yaml`. At minimum:

   ```yaml
   name: your-stack
   display_name: "Your Stack (Language)"
   placeholders:
     - name: project_name
       required: true
   features: []
   hooks:
     post_generate:
       - cmd: "your-install-cmd"
         when: "always"
   validations: []
   run:
     cmd:
       - "your-run-cmd"
   ```

2. Create `templates/stacks/<your-stack>/base/` and put the template files
   there. Use the `.tmpl` suffix on any file that needs to be rendered by
   `text/template`. Files without the suffix are copied verbatim.

3. (Optional) Add overlays as siblings of `base/` — e.g. `docker/`,
   `ci-github/`, `auth-jwt/`, `db-postgres/`. Reference them from the
   `features` block of your manifest.

4. Re-build the binary (`go build .` or `make build`). The new stack is now
   embedded; `api-forge list` will pick it up automatically.

See [`docs/template-authoring.md`](docs/template-authoring.md) for the full
manifest schema, the template helper functions, and overlay / validation
patterns.

---

## Project layout

```
api-forge/
├── cmd/                  # cobra commands (root, new, list, version)
├── internal/
│   ├── engine/           # orchestrator: validates → renders → writes → hooks
│   ├── hooks/            # post_generate hook runner (timeout, when rules)
│   ├── template/         # manifest loader, overlay resolver, renderer
│   ├── tui/              # bubbletea interactive form
│   └── validate/         # name + dir + cross-feature validators
├── templates/
│   ├── embed.go          # //go:embed all:stacks
│   └── stacks/
│       ├── fastify/
│       ├── gin/
│       └── spring/
├── testdata/             # golden files (engine package)
├── docs/                 # template-authoring guide
├── .github/workflows/    # CI + release pipelines
├── .goreleaser.yaml      # multi-OS/arch build matrix
├── .golangci.yaml        # lint config
├── Makefile
├── go.mod / go.sum
└── main.go
```

---

## Development

```bash
make build          # compile to ./bin/api-forge
make test-race      # go test -race ./...
make test-cover     # coverage report (≥ 75% required)
make lint           # golangci-lint run
make goldens        # regenerate golden files under testdata/
make release-snapshot  # goreleaser --snapshot --clean (builds all 6 targets)
```

CI runs `go test -race ./...`, `golangci-lint run`, `goreleaser check`, and a
goreleaser snapshot build on every push.

---

## License

MIT.
