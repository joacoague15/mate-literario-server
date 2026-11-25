# Feature: Foundation

**From build-plan:** feature 1a
**Build attempt:** 1
**Branch:** feature/foundation
**Status:** verified

## Goal

Turn the "Hello, World" `main.go` into a running API skeleton for every later
feature. That means typed config from env vars, JSON logging, a `net/http`
server with timeouts and graceful shutdown, a pgx pool, and the reference
schema applied by goose at startup. Add unauthenticated `/healthz` and
`/readyz`, plus Docker Compose for local Postgres and the API.

## In scope

- Config from env vars, parsed once and checked at startup: `DATABASE_URL`
  (required) and `PORT` (optional, default `8080`)
- `log/slog` JSON logs to stdout
- `net/http` `ServeMux` server bound to `:PORT`, with the four server timeouts
  and graceful shutdown on SIGINT/SIGTERM
- Middleware in this order: panic recovery, request id, request logging
- One JSON error shape (`{"error":{"code","message"}}`), used for unknown
  routes and panics
- `GET /healthz` (process is up) and `GET /readyz` (database reachable)
- pgx v5 pool, created once in `main` with explicit limits, pinged at startup
- goose v3 as a library, with embedded migrations. Migration `00001` is
  `blueprint/reference/schema.sql` converted to goose format. It runs before the
  server starts listening.
- `docker-compose.yml` (Postgres + API), `Dockerfile`, `.dockerignore`,
  `.env.example`
- Docs: `AGENTS.md` Commands (port, health path, compose usage), and the decided
  items in `coding-standards.md` (router, migration tool, layout)

## Out of scope

- Accounts, sessions, auth middleware, sqlc setup (Feature 1b)
- The OpenAPI file. It starts with the first `/v1` endpoint in 1b.
- CORS (no browser consumer yet), first-admin bootstrap (Feature 2)
- CI (`/ci`), Render service setup and deploy, backups
- A test harness (`/tests`). No test command is configured.
- Any change to `blueprint/reference/schema.sql` itself

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review.
`workflow.checkpointCommits` is `disabled`: no commits during the build.
`/complete` creates the single feature commit on `feature/foundation`.

## Build steps

- [x] **1. Config, logging, server skeleton.**
  - `internal/config`: `Load()` reads `PORT`, defaults it to `8080`, and checks
    that it is a valid port number.
  - `internal/server`: the mux, the middleware chain, the JSON error writer,
    `GET /healthz`, the catch-all 404, server timeouts, and
    `Run(ctx)` with graceful shutdown.
  - `main.go` wires config, logger and server, and exits non-zero on startup
    errors.
  - Done when: `go run .` logs a JSON "listening" line with the port.
    `curl localhost:8080/healthz` returns `200 {"status":"ok"}` with an
    `X-Request-Id` header. `curl localhost:8080/nope` returns the JSON 404.
    Each request logs one JSON line. Ctrl+C logs shutdown and exits 0.
    `PORT=abc` exits non-zero with a clear error.
- [x] **2. Local Postgres, pool, readiness.**
  - `docker-compose.yml` with a `db` service: `postgres:17`, a named volume,
    a `pg_isready` healthcheck, and `5432` published to the host.
    Credentials come from `.env`.
  - `.env.example` with `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, and
    a host `DATABASE_URL` for `go run .`.
  - `config.Load()` requires `DATABASE_URL`.
  - `internal/database`: `Open(ctx, url)` builds a `pgxpool.Pool` with
    `MaxConns 10` and `MaxConnLifetime 1h`, then pings with a 10 s timeout.
  - `GET /readyz` pings the database with a 2 s timeout.
  - Done when: with `docker compose up -d db` running, `go run .` starts and
    `/readyz` returns 200. After `docker compose stop db`, `/readyz` returns the
    503 JSON error while `/healthz` stays 200. With `DATABASE_URL` unset, or
    with the database down at startup, the process exits non-zero. Its error
    names the problem but does not print the URL.
- [x] **3. goose migration from the reference schema.**
  - Add `internal/database/migrations/00001_initial_schema.sql`, made from
    `schema.sql`:
    - Add `-- +goose Up`.
    - Remove the file's own `begin;` / `commit;`, because goose already wraps
      the migration in a transaction.
    - Wrap the plpgsql function in `-- +goose StatementBegin` /
      `-- +goose StatementEnd`.
    - Add a `-- +goose Down` that drops the views, trigger, function, tables
      and enum in reverse dependency order.
  - Embed it with `//go:embed`. `database.Migrate(ctx, pool)` runs
    `goose.Up` through `pgx/v5/stdlib`, and `main` calls it after `Open` and
    before `Run`.
  - Done when: on an empty volume, the first start logs the applied version.
    `docker compose exec db psql -U <user> -d <db> -c '\dt'` lists all 11
    tables plus `goose_db_version`, and `\dv` lists `user_xp` and
    `proposal_vote_counts`. A second start applies nothing and serves normally.
    An `UPDATE xp_events ...` fails with the append-only error. A deliberately
    broken migration (tried locally, then reverted) exits before the
    "listening" log.
- [x] **4. Container image and full compose.**
  - Multi-stage `Dockerfile`: build in `golang:1.26` with `CGO_ENABLED=0`, run
    on a minimal base image as a non-root user, `EXPOSE 8080`.
  - Add an `api` service to compose. It builds from the `Dockerfile`, uses
    `DATABASE_URL` pointing at host `db`, has
    `depends_on: db: condition: service_healthy`, and publishes `8080`.
  - Add a `.dockerignore` (`.git`, `.env`, `bin/`, `*.exe`, `blueprint/`,
    `.agents/`, `.claude/`, `.idea/`).
  - Done when: `docker compose up --build` starts both services. The API logs
    its migration and listening lines, and `curl localhost:8080/readyz`
    returns 200 from the container. `docker compose down` stops the API
    gracefully, with a shutdown log line.
- [x] **5. Docs and final gate.**
  - Update the `AGENTS.md` Commands section: compose up/down, the host
    `go run .` env setup for PowerShell, dev port `8080`, health checks
    `/healthz` and `/readyz`. This replaces the TODO.
  - Update the "Status for this project" section of `coding-standards.md`:
    - Mark router (`net/http`), migrations (goose, embedded, run at startup)
      and layout (`main.go` at the root plus `internal/<domain>/`) as decided.
    - Change the Database section's `golang-migrate` default to goose.
  - Done when: `gofmt -l .` prints nothing, `go vet ./...` is clean,
    `go build ./...` passes, `go mod tidy` leaves no diff, and `git status`
    shows no `.env`.

## Files / areas

- `main.go` - wiring only: config, logger, pool, migrate, server, signal context
- `internal/config/config.go` - `Config{Port, DatabaseURL}`, `Load()`
- `internal/server/server.go` - `New(logger, pool)`, routes, `Run(ctx)`
- `internal/server/middleware.go` - recovery, request id, request logging
- `internal/server/respond.go` - JSON and JSON-error writers
- `internal/database/database.go` - `Open`, `Migrate`, embed directive
- `internal/database/migrations/00001_initial_schema.sql`
- `docker-compose.yml`, `Dockerfile`, `.dockerignore`, `.env.example`
- `go.mod` / `go.sum` - add `github.com/jackc/pgx/v5` and
  `github.com/pressly/goose/v3`, both named in the project plan
- `AGENTS.md`, `blueprint/context/coding-standards.md`

## Data / contracts

| Request | Response |
|---|---|
| `GET /healthz` | `200 {"status":"ok"}`. No database access. |
| `GET /readyz`, database pings within 2 s | `200 {"status":"ok"}` |
| `GET /readyz`, database fails | `503 {"error":{"code":"not_ready","message":"database unavailable"}}` |
| Any unmatched path | `404 {"error":{"code":"not_found","message":"not found"}}` |
| Handler panic | `500 {"error":{"code":"internal","message":"internal server error"}}`. Logged with the request id and the panic value, never sent to the client. |

- Every response: `Content-Type: application/json` on JSON bodies, plus
  `X-Request-Id`. The id is a server-generated random 16-byte value in hex.
  A client-supplied id is ignored, so it can't forge log correlation.
- Request log, one line per request: `method`, `route` (`r.Pattern`, or the
  path when unmatched), `status`, `duration_ms`, `request_id`.
- Env vars: `DATABASE_URL` (required, never logged), `PORT` (default `8080`;
  Render sets it in production).
- Server timeouts: `ReadHeaderTimeout` 5 s, `ReadTimeout` 15 s,
  `WriteTimeout` 30 s, `IdleTimeout` 60 s. Shutdown grace period: 10 s.
- Migrations: goose's `goose_db_version` table and file version `00001`.
  Never edit `00001` after it has been applied anywhere. Later schema changes,
  such as 1b's sessions table, become `00002+`.
- Startup order: load config, open the pool and ping, migrate, listen. Any
  failure exits non-zero before listening.

## Testing

No test command is configured (see `AGENTS.md`), so this feature adds no
`_test.go` files. Verification is the manual done-when checks above, plus
`gofmt -l .`, `go vet ./...`, `go build ./...` and `docker compose up --build`.
Run `/tests` before 1b to set up the first unit tests (for example, config
parsing and middleware via `httptest`).

## Notes for the AI

- Keep `main.go` at the repo root so the `go run .` and `go build` commands
  in `AGENTS.md` stay valid. Don't introduce `cmd/`.
- Standard library first. pgx and goose are the only new dependencies. Generate
  request ids with `crypto/rand`. Don't add chi, godotenv, or a logging library.
  Compose reads `.env` itself; for host runs, set env vars in the shell.
- No `init()`, no package-level mutable state, and no `util`/`common` package.
  The pool and logger are passed through constructors.
- Handle each error once. Startup errors are logged in `main`, then exit 1.
  Never put `DATABASE_URL` in an error message.
- After this feature, `internal/database/migrations/00001_initial_schema.sql`
  is what actually runs. `blueprint/reference/schema.sql` stays as design
  documentation. Note that in a comment at the top of the migration.
- `schema.sql` targets PostgreSQL 14+. Compose uses `postgres:17`. Check that
  the `golang:1.26` image satisfies `go 1.26.4` from `go.mod`; pin
  `golang:1.26.4` if it doesn't.
- The Go code doesn't read `.env`. Remember that if `go run .` fails with
  "DATABASE_URL is required".


<!-- blueprint:completion {"schemaVersion":2,"specBytes":10206,"specSha256":"87aac524baaca9a756f28041d66055f5610508586005029dcfbb22b6583edb79","branch":"refs/heads/feature/foundation","head":"85a8ea06da7a057b17eec7652077788a4fe51737","baseRef":"refs/heads/master","baseCommit":"eb586635d2f7d06d34ea6c0c69351fcfba7a171e","sourceTree":"1e10d318e819043fc28212a037aecbb4589d3cd8","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 85a8ea06da7a057b17eec7652077788a4fe51737
**Base commit:** eb586635d2f7d06d34ea6c0c69351fcfba7a171e
**Base ref:** master
**Spec hash:** 87aac524baaca9a756f28041d66055f5610508586005029dcfbb22b6583edb79
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-25T19:57:32Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-25T20:00:02Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD` / `git merge-base master HEAD` / `git status --porcelain --untracked-files=all`: pass (HEAD and merge base match the request; only `blueprint/context/review.md` differed)
- `sha256sum blueprint/context/current-feature.md`: pass (matches Spec hash; spec is tracked, no snapshot needed)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go mod tidy -diff`: pass (no diff)
- `docker compose config --quiet`: pass
- `go test` of a scratch copy of `internal/server` with an `httptest` probe (outside the repo): pass
- `go test ./...` in repo: unavailable (no test command configured, no `_test.go` files)
- `docker compose up --build` and the runtime done-when checks: unavailable (not run; reviewer boundary forbids starting containers)

### Evidence

- All 17 files in the delta reviewed; migration diffed against `blueprint/reference/schema.sql`: only the header comment, `-- +goose Up`, removed `begin;`/`commit;`, `StatementBegin/End` around the plpgsql function, and a `-- +goose Down` dropping all 11 tables, both views, the function and the enum in valid reverse dependency order
- No mid-statement semicolon lines in the migration outside the `StatementBegin/End` block
- `httptest` probe: `/healthz` 200 `{"status":"ok"}`; `/readyz` 200 or 503 `not_ready` with a failing pinger; unknown path and `POST /healthz` give the JSON 404; handler panic gives the JSON 500 with no panic value in the body; client `X-Request-Id` ignored and a fresh 32-hex id returned; one JSON request log line per request
- `DATABASE_URL` never logged: the parse error is replaced with a generic message; pgx v5.13.0 `ConnectError.Error()` includes only user and database name, never the password or URL
- Server timeouts (5/15/30/60 s), 10 s shutdown grace, pool limits (10 conns, 1 h lifetime), 10 s startup ping and 2 s readiness ping match the spec
- Startup order is config, open+ping, migrate, listen; every failure returns to `main`, which logs once and exits 1
- Only pgx v5 and goose v3 added as direct dependencies; no `init()`, no package-level mutable state

### Findings

- F-01 [P3] open - Compose publishes Postgres on all host interfaces with example credentials (docker-compose.yml:9)

### Remaining risk

- `docker compose up --build`, image build, and the runtime done-when checks (first-start migration, `\dt`/`\dv`, append-only trigger, graceful `docker compose down`) were not executed by the reviewer
- No test command is configured: config parsing and middleware have no automated tests (deferred by the spec to `/tests` before 1b)
- goose runs without a session locker, so several instances starting at once could race on migrations; not a current requirement with a single instance
- A handler that panics after writing headers would end with a truncated but normal-looking response; no current handler can do this

## Try it now

Run or do:

```
docker compose up --build
curl.exe -i http://localhost:8080/readyz
```

(Run the curl in a second terminal; on Windows PowerShell use `curl.exe`.)

Expected:

```
HTTP/1.1 200 OK
Content-Type: application/json
X-Request-Id: <32 hex characters>

{"status":"ok"}
```

This proves: the API starts in a container, runs its migrations, and reaches Postgres.
