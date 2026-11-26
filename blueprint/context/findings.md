# Findings

> **Generated file.** The findings ledger: review findings raised by `/audit`
> against the work in progress, each with a durable ID, severity (P0-P3), and
> status. `/implement` marks repaired findings `fixed`, a later `/audit` pass
> moves them to `closed`, and `/complete` refuses to land while any P0 or P1
> finding is `open` or `fixed`, then archives resolved findings with the work
> and resets this file.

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

**File:** internal/account/store.go:33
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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open.
File reference corrected from `store.go:244` (a diff line number) to
`store.go:33`, the first store call; all five methods (store.go:32-113) use the
bare request context.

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

### F-07 [P3] open - internal/server has no tests for its status mapping

**File:** internal/server/server.go:102
**Found:** 2026-11-26 by /audit (scope: full; lens: tests)
**Why it matters:** coding-standards.md (Testing in Go) puts handler status
mapping through `httptest` in the test scope, but `internal/server` has no
test file. Its contract-bearing paths are covered only by the manual runtime
checks from Feature 1a: `/readyz` answering `503 not_ready` when the ping
fails (server.go:105), the catch-all `404 not_found` (server.go:113),
`recoverPanic` turning a panic into a JSON `500 internal` while re-panicking
`http.ErrAbortHandler` (middleware.go:44), and `requestID` replacing a
client-sent `X-Request-Id` (middleware.go:74). A regression in any of these
(for example a middleware reorder that leaves the request id empty in the
panic log) would pass `go test ./...`.
**Suggested fix:** Add `server_test.go` with one table-driven `httptest` test
that calls `New(0, discardLogger, fakePinger, register)` and drives
`s.httpServer.Handler` directly: `/healthz` 200, `/readyz` 200 and 503 (fake
`Ping` returning an error), unknown path 404, a registered route that panics
→ 500 JSON with a non-empty `X-Request-Id`, and a client `X-Request-Id` that
is not echoed back. No new dependency. Current requirement lost: None.
**Resolution:**

### F-08 [P3] open - Member routes' 500 internal row has no handler test

**File:** internal/account/handler_test.go:77
**Found:** 2026-11-26 by /audit independent (scope: current; lens: tests)
**Why it matters:** The spec's Testing section asks the `httptest` suite to
cover "status, `code`, and body shape for every row of the error table". The
`500 internal` row is the only one `TestMemberRoutes` does not exercise: no
case makes `ListActiveUsers` or `ChangeMember` fail, so a regression in the
`writeServiceError` default branch (handler.go:216), such as leaking the
wrapped store error text to the client or answering with a different status,
would still pass `go test ./...`. Low impact; the existing mapping is correct
by inspection.
**Suggested fix:** Give `fakeStore` an optional injected error (for example a
`failWith error` field returned by `ListActiveUsers` and `ChangeMember` when
set) and add two `TestMemberRoutes` cases (list and one change route) that
assert `500`, code `internal`, and that the body does not contain the injected
error text. No new dependency. Current requirement lost: None.
**Resolution:**

### F-09 [P3] unverified - Admin lock and target lock are two statements, so lock order can invert

**File:** internal/account/store.go:149
**Found:** 2026-11-26 by /audit (scope: current; lens: performance)
**Why it matters:** `ChangeMember` locks the active admins (in id order) and
then, in a second statement, the target. A target that became an admin after
the first statement's snapshot is not in the locked admin set, so it is locked
out of order. Constructed interleaving, with A (id 7) the only admin and B
(id 3) a member: tx0 "A grants B" holds A; tx1 "A revokes B" waits on A, then
after tx0 commits holds only A (its snapshot never saw B as an admin); tx3,
any change started after tx0's commit, locks B(3) and then waits on A(7);
tx1 now waits on B(3). That is a deadlock: Postgres aborts one side (`40P01`)
and the caller gets `500 internal`. The same stale snapshot also makes tx1
answer a needless `409 last_admin` even though B is now an admin. Data and the
last-admin guard stay correct. It needs three overlapping admin requests within
milliseconds, so it was not reproduced. Also raised as remaining risk in the
Feature 2 independent review.
**Suggested fix:** Lock the admins and the target in one ordered statement,
for example `select id, is_admin from users where deleted_at is null and
(is_admin or id = $1) order by id for update`. Derive the admin list from the
returned (re-checked) `is_admin` values, and the not-found case from the target
row's absence. One lock pass in id order removes the inversion and the stale
409. Keep `GetActiveUserForUpdate` only if the target's columns are still
needed. Current requirement lost: None.
**Resolution:**

### F-10 [P2] open - Book catalog has no recorded evidence for its SQL find-or-create path

**File:** blueprint/context/current-feature.md:168
**Found:** 2026-11-26 by /audit independent (scope: current; lens: tests)
**Why it matters:** Step 4 is checked, but its Done-when says "Record whether
this smoke test was run", and the spec records nothing either way. The spec's
Testing section says the `on conflict` path is covered only by that smoke test,
and the unit tests use a hand-written fake whose dedup logic is Go
(`strings.ToLower(strings.TrimSpace(...))`, book_test.go:26), not the SQL. So
the feature's core behavior has no automated or recorded evidence: the
expression conflict target in `CreateBookIfAbsent` (queries.sql:5) inferring
`books_title_author_key`, the `pgx.ErrNoRows` -> `GetBookByKey` fallback
(store.go:37-45), and a case- and space-different duplicate answering `200`
with the same id. By inspection the conflict target matches the index
expressions exactly and sqlc 1.29 accepted it, so no defect is confirmed; a
mismatch would surface as a `500` on every duplicate add instead.
**Suggested fix:** Run the step 4 smoke test against `docker compose up
--build` (sign up, POST a book -> 201, POST it again with different case and
surrounding spaces -> 200 with the same id, GET by id -> 200), then record in
the spec whether it ran and its result. If Docker is unavailable, record that
it was not run. No code change. Current requirement lost: None.
**Resolution:**

### F-11 [P3] open - Book store database calls run without a deadline

**File:** internal/book/store.go:29
**Found:** 2026-11-26 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. The new `PgStore` runs `CreateBookIfAbsent`,
`GetBookByKey` (store.go:41), and `GetBook` (store.go:51) on the bare request
context. `http.Server.WriteTimeout` does not cancel the handler context, so a
stalled database holds the request and a pool connection until the client
disconnects. This repeats open finding F-04 (account store) in new code; the
spec scoped F-04 out to `/fix` but kept F-03's bug class out of this package,
not this one. Low impact at the project's scale.
**Suggested fix:** Fix together with F-04: either bound each store call with
`context.WithTimeout` plus `defer cancel()` and one small constant, or bound
the request once in shared middleware so both packages are covered. Current
requirement lost: None.
**Resolution:**
