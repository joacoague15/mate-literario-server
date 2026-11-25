# Coding Standards

> The standards for this project, Go mechanics included. Sections marked
> "default, swap for yours" are library assumptions, not rules about the
> language; replace one when this project picks something else.

## Status for this project

Decided:

- Go 1.26 toolchain, `gofmt` formatting, `go vet ./...` clean
- Standard library first; every dependency is a deliberate choice
- HTTP: standard library `net/http` with `ServeMux` method patterns (no chi)
- Database: PostgreSQL with `pgx` v5 (pool) and `sqlc` for queries; migrations
  with goose v3, embedded in the binary and run at startup before listening
- Layout: `main.go` stays at the repo root (wiring only) with application code
  in `internal/<domain>/`; there is no `cmd/` directory

Not decided yet. Treat the matching sections below as defaults, not facts:

> TODO: linter. `golangci-lint` is not installed and there is no `.golangci.yml`.

Settle each one in `blueprint/project-plan.md`, then run `/overview`.

## Core rules

Policy that holds regardless of language; the Go sections below are the mechanics.

- Smallest change that does the job. No speculative abstraction, no reformatting
  of unrelated lines
- Comments explain why, not what. Delete commented-out code instead of keeping it
- Scope: change only what the active feature or fix needs. Anything else is a
  separate work item
- Tests cover logic that can break: business rules, validation, boundary mapping.
  Not getters, wiring, or the framework itself
- An empty suite must fail rather than pass silently. The test command is
  `go test ./...` and it is the gate for logic changes (see `AGENTS.md`)

## Toolchain

- One Go version, pinned in `go.mod`; do not use features newer than it declares
- `gofmt` output is the only accepted formatting; `goimports` groups imports
  (standard library, third party, this module)
- `go vet ./...` must be clean
- `golangci-lint run` when the repo has a `.golangci.yml`; never disable a linter
  inline without a comment saying why
- `go mod tidy` before committing; no `replace` directives in committed `go.mod`
- Standard library first. Adding a dependency is a deliberate step: say what it
  replaces and why the standard library is not enough

## Project Layout

- `main.go` at the repo root - entry point; wiring only (config, dependencies, start)
- `internal/<domain>/` - application code, grouped by domain (`internal/order`),
  not by layer (`internal/models`, `internal/controllers`)
- No `pkg/` unless the code is meant to be imported by other repos
- No `util`, `common`, `helpers`, or `types` packages; name a package for what it
  provides
- One package per directory; the package name matches the directory name
- No `init()` and no package-level mutable state; pass dependencies explicitly
  through constructors (`NewService(store Store, logger *slog.Logger)`)

## Architecture

- Three layers per domain: handler (transport), service (business rules), store
  (persistence)
- Dependencies point one way: handler to service to store. A store never imports
  a handler
- Services know nothing about HTTP: no `http.Request`, no status codes, no JSON
- Stores know nothing about business rules: they run queries and map rows
- Separate types per boundary: request and response structs for the API, row
  structs for the database. Never serialize a database row straight to JSON
- Business rules live in the service, never in a handler or in SQL

## Naming

- Packages: short, lowercase, one word, no underscores, no plurals
- No stutter: `order.Service`, not `order.OrderService`
- Exported: `MixedCaps`. Unexported: `mixedCaps`. No snake_case and no
  SCREAMING_SNAKE_CASE, constants included
- Initialisms keep one case: `userID`, `HTTPClient`, `parseURL`
- Receivers: one or two letters, the same across every method of a type; never
  `this` or `self`
- Interfaces: `-er` names for single-method interfaces (`Reader`, `Store`); no `I`
  prefix
- Getters have no `Get` prefix: `u.Name()`, not `u.GetName()`
- Errors: `ErrNotFound` for sentinel values, `ValidationError` for types
- Name length follows scope: `i` in a short loop, descriptive names for anything
  that lives longer
- Files: lowercase `snake_case.go`; tests in `snake_case_test.go`

## Types and Interfaces

- Accept interfaces, return concrete types
- Define an interface in the package that consumes it, not the one that
  implements it
- Keep interfaces small (one to three methods). Do not add one until a second
  implementation or a test fake needs it
- No `any` unless the shape is truly unknown (for example arbitrary JSON); prefer
  concrete types, then generics
- Generics only when they remove real duplication
- Make the zero value useful; when it cannot be, provide a `NewX` constructor
- Pick pointer or value receivers per type and stay consistent. Use pointers when
  a method mutates, or the struct holds a mutex or is large
- Struct literals always use field names

## Errors

- Return `error` as the last value. This replaces any `{ success, data, error }`
  result object
- Handle every error. Discarding one with `_` needs a comment saying why
- Handle an error once: log it or return it, never both
- Wrap with context when returning: `fmt.Errorf("load order %s: %w", id, err)`.
  Lowercase, no trailing punctuation, no "failed to" prefix
- Inspect with `errors.Is` and `errors.As`; never match on error strings
- Sentinel errors for conditions callers branch on; custom error types when the
  caller needs data
- No `panic` for control flow. Allowed only for unrecoverable programmer errors
  and `Must` helpers used at startup
- Early returns, happy path on the left; no `else` after a `return`
- Translate at the boundary: handlers map domain errors to status codes and never
  send internal error text to clients

## Context

- `ctx context.Context` is the first parameter of anything that does I/O or can
  block
- Never store a context in a struct; never pass `nil`
- Propagate cancellation and check `ctx.Done()` in loops and long-running work
- Every `WithCancel`, `WithTimeout`, and `WithDeadline` gets a `defer cancel()`
- Every outbound call (HTTP, database, queue) has a timeout
- `context.WithValue` only for request-scoped data (request id, authenticated
  identity) with an unexported key type; never for optional parameters

## Concurrency

- Start sequential. Add concurrency only when a measurement justifies it
- Every goroutine has an owner, a way to stop, and a way to be waited on. No
  fire-and-forget
- Prefer `errgroup.Group` for fan-out that can fail or needs a limit
- The sender owns and closes a channel; receivers never close it
- Guard shared state with a mutex declared directly above the fields it protects;
  never copy a struct that holds one
- Constructors do not start goroutines silently; expose `Run(ctx)` or `Start`
  with a matching stop
- The race detector is part of the gate (see Commands)

## HTTP API (default: standard library `net/http`, swap for yours)

Handlers and server:

- Route with `http.ServeMux` method patterns (`"GET /v1/orders/{id}"`, Go 1.22+)
- Handlers stay thin: decode, validate, call a service, encode
- Validate every input at the boundary; cap body size with `http.MaxBytesReader`
- Strict decoding: `DisallowUnknownFields`, and reject trailing data after the
  JSON value
- Middleware order: panic recovery, request id, request logging, authentication,
  then the handler
- Authenticate in middleware, authorize in the service. Take the caller's
  identity from verified credentials; never trust a client-supplied user id
- Always set server timeouts (`ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`,
  `IdleTimeout`); never use `http.DefaultClient` for outbound calls
- Graceful shutdown: `signal.NotifyContext` plus `srv.Shutdown(ctx)`
- Health endpoints, unauthenticated: `GET /healthz` (process is up) and
  `GET /readyz` (database reachable)

API design:

- Version in the path (`/v1`). A breaking change goes in a new version; never
  change the meaning of an existing field
- Resources are plural nouns (`/v1/orders`, `/v1/orders/{id}`); no verbs in paths
- Status codes: 200 read or update, 201 create, 204 no body, 400 malformed
  request, 401 unauthenticated, 403 forbidden, 404 not found, 409 conflict,
  422 validation failure, 500 unexpected
- One JSON error shape for the whole API: `{ "error": { "code", "message" } }`.
  `code` is a stable machine-readable string; `message` is safe to show
- Every list endpoint paginates, with a default and a maximum limit; use cursor
  pagination for tables that grow without bound
- JSON fields use one case style across the API (default: `snake_case`)
- Timestamps are RFC 3339 in UTC; ids are strings in JSON
- Writes that a client may retry must be idempotent (a natural key or an
  `Idempotency-Key` header)
- Keep the API contract in one place (default: an OpenAPI file), updated in the
  same diff as the handler

## Database (default: PostgreSQL with `pgx` and `sqlc`, swap for yours)

- Parameterized queries only; never build SQL with string concatenation or
  `fmt.Sprintf`
- Pass `ctx` to every query
- Transactions: `defer tx.Rollback(ctx)` right after begin, commit as the last
  step; keep them short, with no network calls inside
- Always close rows and check `rows.Err()`
- Schema changes only through versioned migration files (default:
  goose, embedded in the binary); never edit a migration that has already been applied
- Production deployments run migrations before the app starts
- Scope every user-owned query by the authenticated user id
- Database access sits behind a small store interface owned by the package that
  uses it
- One connection pool per process, created in `main`, with explicit limits (max
  connections, max connection lifetime)
- Explicit column lists; no `SELECT *`
- No queries inside loops (N+1); join or batch instead
- Index every foreign key, and every column a frequent query filters or sorts on
- Integrity rules live in the database (`NOT NULL`, `UNIQUE`, foreign keys,
  `CHECK`), not only in Go
- `timestamptz` in UTC for time; integer minor units or `numeric` for money,
  never floats
- Driver errors stop at the store: map "no rows" to `ErrNotFound` and unique
  violations to a conflict error before returning
- Migrations stay compatible with the version already running (expand, then
  contract): add the new column, backfill, switch the code, and drop the old
  column in a later release

## Configuration and Logging

- Config comes from environment variables, parsed once in `main` into a typed
  struct and validated at startup; fail fast on a missing value
- No secrets in code, logs, or error messages
- Structured logging with `log/slog`; no `fmt.Println` or `log.Printf` in
  application code
- Log at the boundary (handler or `main`) with the request id attached
- Log each request once: method, route, status, duration, request id
- Never log tokens, passwords, or request bodies that carry personal data

## Doc Comments

Adds the Go format to the Comments rule under Core rules above.

- Every exported identifier gets a doc comment that starts with its name:
  `// Store persists orders.` One line is usually enough
- One package comment per package, in the file that best represents it

## Testing in Go

When tests are required, what is in scope, and the gate are defined under Core
rules above. This section only covers how to write them in Go.

- Runner: `go test`. Test files are named `x_test.go`
- Table-driven tests with `t.Run` subtests once there are more than two cases
- Standard library `testing` first; `go-cmp` for comparing structs (default, swap
  for yours)
- Fakes are small hand-written implementations of the consumer's interface; no
  mocking framework by default
- `httptest` for handlers; `t.TempDir()` and `t.Cleanup()` for resources;
  `t.Helper()` in every test helper; `t.Parallel()` where tests share no state
- Time-dependent logic takes an injected clock (`func() time.Time`); no
  `time.Sleep` in tests
- Added to the test scope: service functions, and handler decoding, validation,
  and status mapping through `httptest`
- Integration tests, when opted in: a real PostgreSQL (default:
  `testcontainers-go`), behind the `integration` build tag, with migrations
  applied from the real migration files

## Commands

Values to use when `/tests` or `/ci` declares commands in `AGENTS.md`. This list
does not declare them by itself.

- Typecheck: `go vet ./...`
- Lint: `golangci-lint run` (only when configured)
- Test: `test -n "$(find . -name '*_test.go' -print -quit)" && go test -race ./...`
- Build: `go build ./...`
- Integration tests: `go test -tags=integration ./...` (only when opted in; not
  part of Verify)
- Verify: `go vet ./... && <test command> && go build ./...`

The `find` guard exists because `go test` exits 0 when no test files exist, and
Core rules say an empty suite must fail.