# Feature: Accounts

**From build-plan:** feature 1b
**Build attempt:** 1
**Branch:** feature/accounts
**Status:** verified

## Goal

Members can sign up, log in and log out. Every protected request is
authenticated by a random session token sent as `Authorization: Bearer <token>`.
Only a SHA-256 hash of the token is stored. Tokens never expire, are revoked on
logout, and stop working the moment a member is removed. This also introduces
the patterns later features reuse: sqlc-generated queries, the shared JSON
request/response helpers, the auth middleware, and the OpenAPI file.

## In scope

- `POST /v1/users`: sign up. Creates the user and a session in one
  transaction, and returns `201` with a token and the user.
- `POST /v1/sessions`: log in. Returns `201` with a new token and the user.
- `DELETE /v1/sessions/current`: log out. Needs a token, deletes only that
  session, and returns `204`.
- Auth middleware (`RequireAuth`):
  - Resolves the bearer token to an identity (session id, user id, is_admin)
    and puts it in the request context.
  - Rejects missing, malformed, unknown, or removed-user tokens with `401`.
- Migration `00002_sessions.sql`
- sqlc set up for the account queries, run through Docker, with the
  generated code committed
- `internal/api`: the shared JSON writers (moved from `internal/server`) plus
  a strict JSON body decoder
- `server.New` accepts a route-registration function, so domains add routes
  without `server` importing them
- `openapi.yaml`: the first API reference, covering these three endpoints plus
  `/healthz` and `/readyz`
- `AGENTS.md`: the sqlc generate command

## Out of scope

- Admin grant/revoke, removing members, and first-admin bootstrap
  (Feature 2). Here, "removed" means `users.deleted_at` is set, which this
  feature only reads.
- A "who am I" or profile endpoint (Feature 11). Login and sign-up responses
  already return the user.
- Password change or reset, email verification, login rate limiting, session
  listing, and "log out everywhere"
- CORS (no UI origin known yet)
- A database integration test harness (testcontainers or similar)

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review.
`workflow.checkpointCommits` is `disabled`. `/complete` creates the single
feature commit on `feature/accounts`. This feature touches authentication and a
migration, so the configured `when-sensitive` independent review applies before
`/complete`.

## Build steps

- [x] **1. Shared JSON helpers and route registration (no behavior change).**
  - Move `writeJSON`/`writeError` from `internal/server/respond.go` into a new
    `internal/api` package as `api.WriteJSON` / `api.WriteError`.
  - Add `api.DecodeJSON(w, r, dst) error`. It caps the body at 64 KiB with
    `http.MaxBytesReader`, uses `DisallowUnknownFields`, and rejects trailing
    data after the JSON value.
  - Change `server.New` to take `register func(*http.ServeMux)`. It is called
    after the health routes and before the catch-all 404 is registered.
  - Done when: `go build ./...` and `go vet ./...` pass, and a running server
    still answers `/healthz` 200, `/readyz` 200, and `/nope` with the JSON 404,
    with identical bodies.
- [x] **2. Sessions table and sqlc.**
  - Add `internal/database/migrations/00002_sessions.sql` (contract below),
    with Up and Down sections.
  - Add `sqlc.yaml`: engine `postgresql`, schema
    `internal/database/migrations`, queries `internal/account/queries.sql`,
    Go output `internal/account/accountdb` (package `accountdb`),
    `sql_package: pgx/v5`.
  - Write the five queries listed under Data / contracts.
  - Generate with `docker run --rm -v "${PWD}:/src" -w /src sqlc/sqlc:1.29.0 generate`.
    If that tag doesn't pull, use the newest available 1.x tag and record it in
    `AGENTS.md`.
  - Done when:
    - The server starts and logs `migrations applied` with `[2]` on the
      existing database.
    - `\d sessions` shows the four columns, the unique `token_hash`, the FK to
      `users`, and `sessions_user_id_idx`.
    - Running generate a second time produces no diff.
    - `go build ./...` passes.
- [x] **3. Sign up.**
  - `internal/account` holds the service, the store over `accountdb`, and the
    handler.
  - The service validates input (rules below), hashes the password with bcrypt
    (`bcrypt.DefaultCost`), and generates the token.
  - The store inserts the user and session in one transaction and maps a
    `23505` unique violation on `users_email_key` to a conflict error.
  - Register `POST /v1/users` from `main.go` through the new hook.
  - Done when:
    - A valid sign-up returns `201` with `token` (43 chars) and `user`.
    - Signing up again with the same email in different case returns
      `409 email_taken`.
    - Each of these returns `422 validation_failed` with a message naming the
      field: an invalid email, a blank display name, a 61-character display
      name, an empty password, and a 73-byte password.
    - Malformed JSON and an unknown field each return `400 invalid_json`.
    - In psql, the user row has a `$2a$`/`$2b$` hash, and the session row's
      32-byte `token_hash` is not the token itself.
- [x] **4. Log in, auth middleware, log out.**
  - Add `POST /v1/sessions`, `RequireAuth`, and `DELETE /v1/sessions/current`.
  - Done when:
    - Login with the right password returns `201` with a new token and the
      user.
    - Each of these returns `401 invalid_credentials` with the same message:
      a wrong password, an unknown email, and a user with `deleted_at` set via
      psql.
    - A login body with an empty email or password returns
      `422 validation_failed`.
    - Logout with a token returns `204`, and repeating it with the same token
      returns `401 unauthenticated`.
    - A missing header, a non-Bearer scheme, and a garbage token each return
      `401 unauthenticated` with `WWW-Authenticate: Bearer`.
    - Setting `deleted_at` on a logged-in user makes their existing token
      return `401` on the next request.
    - With two logins for one user, logging out one leaves the other working
      (its logout still returns `204`).
- [x] **5. OpenAPI and docs, then final gate.**
  - Write `openapi.yaml` (OpenAPI 3.1) at the repo root:
    - the three endpoints, `/healthz` and `/readyz`
    - the request and response schemas, the error shape, and every status
      listed below
    - a `bearerAuth` security scheme on logout
  - Add the sqlc generate command to `AGENTS.md` Commands.
  - Done when:
    - Every route registered in code appears in `openapi.yaml` with matching
      statuses and fields, checked against the handlers.
    - `gofmt -l .` prints nothing and `go vet ./...` and `go build ./...`
      pass.
    - `go mod tidy -diff` shows no diff, and sqlc regenerate shows no diff.

## Files / areas

- `internal/api/respond.go`, `internal/api/decode.go`: new. `respond.go`
  moves here from `internal/server`.
- `internal/server/server.go`: use `api.*` and add the `register` hook.
  `internal/server/middleware.go` uses `api.WriteError`.
- `internal/database/migrations/00002_sessions.sql`
- `sqlc.yaml`, `internal/account/queries.sql`, and
  `internal/account/accountdb/*` (generated, never hand-edited)
- `internal/account/service.go`: validation, bcrypt, tokens, and the `Store`
  interface it owns
- `internal/account/store.go`: wraps `accountdb.Queries`, runs transactions,
  and maps errors
- `internal/account/handler.go`: routes, decoding, status mapping, and
  `RequireAuth`
- `internal/account/identity.go`: the `Identity` type plus
  `WithIdentity`/`IdentityFrom` context helpers, using an unexported key
- `main.go`: build the account store, service and handler, and pass
  `handler.Register` to `server.New`
- `go.mod`/`go.sum`: add `golang.org/x/crypto` (bcrypt is named in the plan)
- `openapi.yaml`, `AGENTS.md`

## Data / contracts

**Migration `00002_sessions.sql`**

```sql
create table sessions (
    id         bigint generated always as identity primary key,
    user_id    bigint      not null references users (id),
    token_hash bytea       not null unique,
    created_at timestamptz not null default now()
);
create index sessions_user_id_idx on sessions (user_id);
-- Down: drop table sessions;
```

**Token:** 32 bytes from `crypto/rand`, encoded with `base64.RawURLEncoding`
(43 characters). It's returned to the client once and never logged. The stored
value is `sha256(token string)` as 32 raw bytes, looked up through the unique
index.

**Validation (sign-up)**

| Field | Rule | Notes |
|---|---|---|
| `email` | After trimming spaces: 1 to 254 bytes, and `net/mail.ParseAddress` must succeed with `addr.Address == input` (no display-name forms) | Stored as trimmed, case preserved. Uniqueness is case-insensitive through `lower(email)`. |
| `display_name` | After `strings.TrimSpace`: 1 to 60 characters, counted as runes | Stored trimmed |
| `password` | 1 to 72 bytes. Not trimmed. No other rules. | A 73-byte password is rejected, never truncated |

Login only requires non-empty `email` and `password` (`422` otherwise).

**Endpoints** (all JSON; ids are strings; `created_at` is RFC 3339 in UTC)

| Request | Success | Errors |
|---|---|---|
| `POST /v1/users` `{"email","password","display_name"}` | `201 {"token","user"}` | `400 invalid_json`, `422 validation_failed`, `409 email_taken` (includes removed members' emails) |
| `POST /v1/sessions` `{"email","password"}` | `201 {"token","user"}` | `400 invalid_json`, `422 validation_failed`, `401 invalid_credentials` ("email or password is incorrect"; the same for an unknown email, a wrong password, or a removed member) |
| `DELETE /v1/sessions/current` + Bearer | `204`, no body | `401 unauthenticated` |

- `user` = `{"id":"1","email":"...","display_name":"...","is_admin":false,"created_at":"2026-11-25T20:00:00Z"}`
- `401 unauthenticated` always sets `WWW-Authenticate: Bearer` and has the
  message "missing or invalid token".
- Unexpected errors return `500 internal`. They're logged once in the handler
  with the request id, and the details never reach the client.

**Queries (`internal/account/queries.sql`)**, all with explicit column lists:

- `CreateUser :one`: insert email, password_hash, display_name; return id,
  email, display_name, is_admin, created_at
- `GetActiveUserByEmail :one`: `where lower(email) = lower($1) and deleted_at is null`;
  also return password_hash
- `CreateSession :one`: insert user_id, token_hash; return id
- `GetSessionIdentity :one`: sessions joined to users on `token_hash = $1`
  and `users.deleted_at is null`; return session id, user id, is_admin
- `DeleteSession :exec`: `where id = $1`

**Trust boundary:** the identity comes only from the token lookup, never from
the request body or URL. Logout deletes the session id taken from the
identity, so a member can only end their own current session.

## Testing

The test command is `go test ./...` (set up by `/tests`). Logic steps add
focused, table-driven unit tests, and each step's check includes
`go test ./...`:

- `internal/api`: `DecodeJSON` accepts valid JSON, and rejects malformed
  JSON, an unknown field, trailing data, and a body over 64 KiB.
- `internal/account` service, using a fake `Store`:
  - sign-up validation boundaries: an email with surrounding spaces is
    trimmed; display-name forms, 255-byte emails, blank and 61-rune display
    names, and empty and 73-byte passwords are rejected
  - the stored hash is bcrypt and never the plain password
  - the token is 43 base64url characters, and only its SHA-256 reaches the
    store
  - login maps a missing user and a wrong password to the same error
- `RequireAuth` through `httptest` with a fake lookup: a missing header, a
  non-Bearer scheme, and an unknown token give `401` with
  `WWW-Authenticate: Bearer`; a valid token reaches the handler with the
  identity in context.

Store and database behavior (transactions, unique violation mapping, the
removed-user join) has no test harness. It's covered by the manual done-when
checks against the Compose database: curl, plus psql through
`docker compose exec`.

## Notes for the AI

- Layers: the handler decodes and maps errors to statuses. The service holds
  the rules and knows nothing about HTTP. The store runs queries and maps
  driver errors (no rows becomes `ErrNotFound`, `23505` on `users_email_key`
  becomes `ErrEmailTaken`). Business rules never go in SQL or handlers.
- Transactions: `tx, _ := pool.Begin(ctx)`, then
  `defer tx.Rollback(ctx)`, then `accountdb.New(tx)`, then commit last. Only
  sign-up needs one.
- Don't log passwords, tokens, token hashes, or request bodies. Logging the
  user id is fine.
- The bcrypt compare time differs between unknown and known emails. That's
  accepted, because sign-up already reveals whether an email exists (409).
  Don't add dummy-hash machinery.
- `RequireAuth` wraps only the routes that need it. Sign-up and login stay
  public.
- The sqlc image runs on Linux in Docker, so the generated code comes out LF,
  which matches `.gitattributes`. Never hand-edit `accountdb/`.
- Keep `internal/api` small: only the writers and the decoder. No
  `util`/`common` package.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":13208,"specSha256":"71e2752ded268e93bee2dbd598487113336388f6b54ffad4d2f37300c8026101","branch":"refs/heads/feature/accounts","head":"9e1db59204fe2e5ad85fd99fc69876b99ba29bb0","baseRef":"refs/heads/master","baseCommit":"a205a455b5e7aa0b41d66cbd7c2b4f1cd725a395","sourceTree":"5e21e9cda12974f78550f41db0b0c3a05150e5c2","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 9e1db59204fe2e5ad85fd99fc69876b99ba29bb0
**Base commit:** a205a455b5e7aa0b41d66cbd7c2b4f1cd725a395
**Base ref:** master
**Spec hash:** 71e2752ded268e93bee2dbd598487113336388f6b54ffad4d2f37300c8026101
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-25T20:47:00Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-25T20:49:17Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD` / `git merge-base master HEAD` / `git status --porcelain`: pass (HEAD = target, merge base = base, only `blueprint/context/review.md` modified)
- `sha256sum blueprint/context/current-feature.md`: pass (matches Spec hash; spec is tracked, no snapshot needed)
- `go build ./...`: pass
- `go vet ./...`: pass
- `gofmt -l .`: pass (no output)
- `go test -count=1 ./...`: pass (account, api, config)
- `go mod tidy -diff` (offline, `GOPROXY=off`): pass (no diff)
- `go test -race ./...`: unavailable (needs cgo; documented in AGENTS.md)
- sqlc regenerate no-diff check: unavailable (needs Docker)
- Manual done-when checks against the Compose database (curl, psql): unavailable (need running server and Postgres)

### Evidence

- Reviewed all 28 files in the delta: `internal/account/*` (service, store, handler, identity, queries, generated `accountdb`), `internal/api/*`, `internal/server/*`, `internal/database/migrations/00002_sessions.sql`, `main.go`, `sqlc.yaml`, `openapi.yaml`, `go.mod`/`go.sum`, tests, and the doc/plan edits; read `00001_initial_schema.sql` for the `users_email_key` unique index on `lower(email)`.
- Trust boundary holds: identity comes only from the SHA-256 token lookup joined on `users.deleted_at is null`; logout deletes the session id from that identity; no token, hash, password, or body is logged.
- Sign-up transaction follows begin/defer rollback/commit-last; `23505` on `users_email_key` maps to `ErrEmailTaken`; all queries are parameterized with explicit column lists.
- Strict decoder caps bodies at 64 KiB, disallows unknown fields, and rejects trailing data; tests cover each case.
- Every registered route appears in `openapi.yaml`; statuses match handlers except the undocumented `500` (F-05).

### Findings

- F-03 [P3] open: NUL in display name or login email returns 500 instead of 422/401
- F-04 [P3] open: account database calls run without a deadline
- F-05 [P3] open: `openapi.yaml` omits the 500 internal response
- F-06 [P3] open: handler status mapping has no httptest coverage

### Remaining risk

- `go test -race ./...` unavailable locally (no cgo/C compiler).
- sqlc regenerate no-diff check not run (needs Docker); generated code was reviewed by reading only.
- Store and database behavior (transaction, unique-violation mapping, removed-user join, migration apply) has no automated harness, and the manual Compose done-when checks were not re-run in this review.
- No dependency vulnerability scan was run; `golang.org/x/crypto v0.59.0` was not checked against advisories.
- Ledger entries F-01 and F-02 (`fixed`) concern files outside this delta and were not re-examined.

## Try it now

Run or do (PowerShell, after `docker compose up -d --build`):

```powershell
Invoke-RestMethod -Method Post -Uri http://localhost:8080/v1/users -ContentType "application/json" -Body (@{email="ana@example.com"; password="123"; display_name="Ana"} | ConvertTo-Json)
```

Expected: an object with a 43-character `token` and a `user` with `email=ana@example.com`, `display_name=Ana`, `is_admin=False`.

This proves: sign-up creates an account and logs the member in, returning a session token and the user.
