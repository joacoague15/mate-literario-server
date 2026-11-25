# Findings

> **Generated file.** The findings ledger: review findings raised by `/audit`
> against the work in progress, each with a durable ID, severity (P0-P3), and
> status. `/implement` marks repaired findings `fixed`, a later `/audit` pass
> moves them to `closed`, and `/complete` refuses to land while any P0 or P1
> finding is `open` or `fixed`, then archives resolved findings with the work
> and resets this file.

### F-01 [P3] fixed - Compose publishes Postgres on all host interfaces with example credentials

**File:** docker-compose.yml:9
**Found:** 2026-11-25 by /audit independent (scope: current; lens: security)
**Why it matters:** `"5432:5432"` binds the dev database to every host
interface (Docker also bypasses host firewalls such as ufw on Linux). With the
`.env.example` credentials copied as-is, anyone on the same network can log in
to the local database. Low impact because it is local dev data only.
**Suggested fix:** Bind to loopback: `"127.0.0.1:5432:5432"` (optionally the
same for `"127.0.0.1:8080:8080"`). Host `go run .`, `psql` via `docker compose
exec`, and the `api` service (which uses the compose network) all keep working.
Current requirement lost: None (LAN access to the dev database is not a
requirement).
**Resolution:**

### F-02 [P2] fixed - No .gitattributes: Windows checkouts turn sources to CRLF and fail gofmt

**File:** .gitattributes (missing)
**Found:** 2026-11-25 by /audit (scope: full; lens: quality)
**Why it matters:** The machine's system git config sets `core.autocrlf=true`
and the repo declares no line-ending policy. Committed blobs are LF
(`git ls-files --eol` shows `i/lf`), but every checkout rewrites the working
tree as CRLF (`w/crlf`). On a clean `master`, the documented format check
`gofmt -l .` lists all 6 Go files, and `go mod tidy -diff` reports a full diff
of `go.sum`. Every later `/implement` and `/complete` gate that runs gofmt
will fail spuriously, or tempt a "reformat everything" change. Blueprint's
overview fingerprint also hashes working-tree bytes, so the CRLF plans will
look like drift.
**Suggested fix:** Add a one-line `.gitattributes` with `* text=auto eol=lf`.
Commit it, then refresh the working copy from a clean tree (for example
`git rm -r --cached -q . && git reset --hard`, run only with no uncommitted
work) so the files come back as LF. Committed history is unaffected because
the index is already LF. Current requirement lost: None.
**Resolution:**

### F-03 [P3] open - NUL characters in display name or login email reach Postgres and return 500

**File:** internal/account/service.go:188
**Found:** 2026-11-25 by /audit independent (scope: current; lens: security)
**Why it matters:** JSON `"\u0000"` decodes to a Go string containing a NUL
byte. `validateSignUp` accepts it in `display_name` (`strings.TrimSpace` keeps
it and the rune count is within 1-60), and `LogIn` (service.go:116) only checks
that the email is non-empty. PostgreSQL `text` cannot store or compare a 0x00
byte, so the insert or the `lower($1)` lookup fails with an encoding error, and
the handler answers `500 internal` and logs an error. Any anonymous caller can
trigger it on sign-up or login. No data or secret is exposed; the contract says
these inputs should get `422 validation_failed` (sign-up) or
`401 invalid_credentials` (login).
**Suggested fix:** Reject `\x00` in the service: in `validateSignUp`, fail
`display_name` (and, for symmetry, `email`, though `net/mail` already rejects
it) when `strings.ContainsRune(s, 0)`; in `LogIn`, return
`ErrInvalidCredentials` for an email containing NUL, mirroring the existing
over-72-byte password short-circuit. Add the two cases to the existing
table-driven tests. Current requirement lost: None.
**Resolution:**

### F-04 [P3] open - Account database calls run without a deadline

**File:** internal/account/store.go:244
**Found:** 2026-11-25 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. The new store methods (sign-up transaction, user lookup,
session insert, session lookup on every authenticated request, session delete)
use the bare request context. `http.Server.WriteTimeout` does not cancel the
handler's context, so a stalled database holds a request, and one of the 10
pool connections, until the client disconnects. `/readyz` already uses a 2 s
timeout, so this is drift from an existing pattern. Low impact at the
project's scale.
**Suggested fix:** Bound each store call with `context.WithTimeout(ctx, ...)`
plus `defer cancel()` (one small constant in `store.go`), or bound the request
once in the account handlers. Current requirement lost: None.
**Resolution:**

### F-05 [P3] open - openapi.yaml omits the 500 internal response

**File:** openapi.yaml:54
**Found:** 2026-11-25 by /audit independent (scope: current; lens: quality)
**Why it matters:** The spec's Data / contracts section says unexpected errors
return `500 internal`, and step 5 asks for every listed status. All three
account endpoints can return it (`writeServiceError` default branch,
`RequireAuth` lookup failure, logout delete failure in
internal/account/handler.go:46 and :116), but no operation documents a `500`
response, so the future UI's reference is incomplete.
**Suggested fix:** Add one shared `components/responses/Internal` (Error
schema, code `internal`) and reference it as `"500"` on the three `/v1`
operations. Current requirement lost: None.
**Resolution:**

### F-06 [P3] open - Handler status mapping has no httptest coverage

**File:** internal/account/handler.go:125
**Found:** 2026-11-25 by /audit independent (scope: current; lens: tests)
**Why it matters:** coding-standards.md (Testing in Go) puts handler decoding,
validation, and status mapping through `httptest` in the test scope. Only
`RequireAuth` is tested at the HTTP layer. `writeServiceError`,
`writeInvalidJSON`, the `201` response shape (`id` as a string, UTC RFC 3339
`created_at`), and the logout `204` path are covered only by the manual curl
checks. A wrong status, code string, or JSON field name would pass
`go test ./...`.
**Suggested fix:** Add one table-driven `httptest` test that runs
`Handler.Register` on a mux with the existing `fakeStore`: sign-up `201` (body
fields), `400 invalid_json`, `422 validation_failed`, `409 email_taken`, login
`401 invalid_credentials`, and logout `204`. Current requirement lost: None.
**Resolution:**
