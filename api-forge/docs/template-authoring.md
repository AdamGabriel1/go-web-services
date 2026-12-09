# Template authoring guide

This document describes the format of `manifest.yaml`, the overlay model, and
the template helper functions available to every `.tmpl` file inside
`templates/stacks/<stack>/`.

## Layout

Every stack lives under `templates/stacks/<stack>/` and MUST contain a
`manifest.yaml`. The tree looks like:

```
templates/stacks/<stack>/
├── manifest.yaml
├── base/                          # always rendered first
│   ├── package.json.tmpl
│   ├── src/index.js.tmpl
│   └── .gitignore
├── auth-jwt/                      # overlay applied when --auth=jwt
│   └── src/plugins/auth.js.tmpl
├── docker/                        # overlay applied when --docker
│   ├── Dockerfile.tmpl
│   └── .dockerignore
├── ci-github/
│   └── .github/workflows/ci.yml.tmpl
└── db-postgres/
    └── src/db/index.js.tmpl
```

The base directory is always named `base`. Overlay directory names are
free-form; the manifest's `features[].overlay` field decides which directory
to render for a given variant.

## `manifest.yaml`

```yaml
name: fastify
display_name: "Fastify (Node.js)"
placeholders:
  - name: project_name
    required: true
features:
  - name: auth
    variants: [jwt, oauth]
    overlay: "auth-{{variant}}"
  - name: docker
    overlay: docker
  - name: ci
    variants: [github, gitlab]
    overlay: "ci-{{variant}}"
  - name: db
    variants: [postgres, mysql, sqlite]
    overlay: "db-{{variant}}"
hooks:
  post_generate:
    - cmd: "npm install"
      when: "always"
    - cmd: "npm run lint -- --fix"
      when: "ci"
validations:
  - id: oauth-requires-db
    expr: "auth == 'oauth' -> db != ''"
    message: "auth=oauth requires --db=<postgres|mysql|sqlite>"
run:
  cmd:
    - "npm install"
    - "npm run dev"
```

### Fields

| Field | Description |
| --- | --- |
| `name` | Stack identifier (matches the directory name). |
| `display_name` | Human-friendly name shown by `api-forge list`. |
| `placeholders` | Reserved for future use; today the only declared placeholder is `project_name` (always set). |
| `features` | Feature groups that map to overlays. |
| `features[].name` | Feature name (matches the CLI flag, e.g. `auth`). |
| `features[].variants` | Allowed variant strings. Empty for boolean features like `docker`. |
| `features[].overlay` | Template directory under the stack root. Use `{{variant}}` for variant features. |
| `features[].requires` | Feature names that MUST also be active (any variant) when this feature is on. |
| `hooks.post_generate[].cmd` | Shell command run after the scaffold is written. |
| `hooks.post_generate[].when` | `always` / `ci` (alias of any CI variant) / a feature name. |
| `validations[].id` | Stable rule identifier used in error messages. |
| `validations[].expr` | Rule expression (see grammar below). |
| `validations[].message` | Human-readable message shown when the rule fails. |
| `run.cmd` | Per-stack next-step commands printed after a successful generation. |

### Validation grammar

The expression is intentionally tiny — two clauses separated by `->`:

```
<var> <op> '<value>' -> <var> <op> '<value>'
```

- `<var>` is a feature name (`auth`, `db`, `ci`, `docker`).
- `<op>` is `==` or `!=`.
- `<value>` is a single-quoted literal. The empty literal `''` means
  "unset" / "none".

The left side is the precondition. When it is satisfied, the right side MUST
also be satisfied.

Examples:

```yaml
# oauth requires some db variant
expr: "auth == 'oauth' -> db != ''"

# when ci=github, docker must also be on (variant 'true')
expr: "ci == 'github' -> docker == 'true'"
```

Malformed expressions are treated as failures (the rule's `message` is used).

### Overlay ordering

Overlays are applied **alphabetically by feature name**, which makes the
result deterministic. If two overlays (or a base file and an overlay) claim the
same destination path, generation fails with `file conflict` and exit code
**3**. There is no silent overwrite.

### Atomicity

The renderer collects every file in memory first. Only if the plan succeeds
does the engine write it to `<out>.tmp-<rand>` and `os.Rename` into place.
An error mid-write cleans up the temp directory and leaves the destination
untouched.

### File permissions

Files whose names end in `.sh`, `.ps1`, `mvnw`, or `gradlew` are written with
mode `0755` (executable). Everything else is `0644`.

## Template helpers

Every `.tmpl` file is rendered by `text/template` against a `Data` struct:

```go
type Data struct {
    ProjectName string                 // kebab-case, validated
    Stack       string                 // e.g. "fastify"
    Auth        string                 // "jwt", "oauth", "none", or ""
    DB          string                 // "postgres", "mysql", "sqlite", "none", or ""
    CI          string                 // "github", "gitlab", "none", or ""
    Docker      bool                   // true when --docker
    Vars        map[string]string      // --var key=value pairs
}
```

Custom functions available in every template:

| Func | Example | Result |
| --- | --- | --- |
| `kebab` | `{{kebab .ProjectName}}` | `my-api` |
| `snake` | `{{snake .ProjectName}}` | `my_api` |
| `pascal` | `{{pascal .ProjectName}}` | `MyApi` |
| `camel` | `{{camel .ProjectName}}` | `myApi` |
| `lower` | `{{lower .Stack}}` | `fastify` |
| `upper` | `{{upper .Stack}}` | `FASTIFY` |
| `title` | `{{title "hello"}}` | `Hello` |

Plus all the standard `text/template` builtins (`if`, `range`, `eq`, `or`,
`and`, etc.) and the conditional patterns shown below.

## Conditional patterns

### Render a block only when a variant is active

```go
{{if eq .Auth "jwt"}}
await app.register(import('./plugins/auth.js'));
{{end}}
```

### Pick between several variants

```go
{{if eq .DB "postgres"}}
await app.register(import('./db/postgres.js'));
{{else if eq .DB "mysql"}}
await app.register(import('./db/mysql.js'));
{{else if eq .DB "sqlite"}}
await app.register(import('./db/sqlite.js'));
{{end}}
```

### Boolean feature

```go
{{if .Docker}}
# Dockerfile generated by api-forge
{{end}}
```

## Hooks

Hooks are declared in `manifest.yaml` and run only after the scaffold has
been written and renamed into place.

| `when` value | Behaviour |
| --- | --- |
| `always` (or empty) | Always runs. |
| `ci` | Runs only when the `ci` feature is active (any variant). |
| A feature name (`docker`, `auth`, …) | Runs only when that feature is active. |

The hook runner uses the platform shell (`/bin/sh -c` on Unix, `cmd /c` on
Windows). Each hook has a 5-minute timeout. A non-zero exit aborts the flow
with exit code **4**; the on-disk project is preserved so the user can finish
manually.

Hooks are never user-supplied at runtime. The `--var` flag cannot inject
commands — only template placeholders.

## Audit metadata

Every successful generation writes `.api-forge.json` at the destination root:

```json
{
  "cli_version": "0.1.0",
  "stack": "fastify",
  "project_name": "myapi",
  "features": {
    "auth": "jwt",
    "db": "postgres",
    "ci": "github",
    "docker": "true"
  },
  "overlays": ["auth-jwt", "ci-github", "db-postgres", "docker"],
  "generated_at": "2025-11-21T02:37:50Z"
}
```

This file is intended for a future `update` command (out of scope for v0.1).
