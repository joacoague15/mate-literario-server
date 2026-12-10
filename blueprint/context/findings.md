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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open. `validateSignUp` (service.go:198) and `LogIn` still accept NUL. The new `internal/book` package rejects NUL (book.go:92), so the bug class is now confined to `account`.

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
bare request context. Re-examined again 2026-11-26 by /audit (scope:
full): still open; unchanged.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 17,
target 049f94a): still open, one call wider; P3 stands. The new
`PgStore.GetActiveUser` (store.go:89-90) also runs on the bare request
context. `GET /v1/users/me` therefore makes two unbounded single-row reads
per request (the session lookup in `RequireAuth`, then the user lookup).
Neither takes a row lock or opens a transaction, so a stalled database costs
one pool connection per request and blocks no writer. The suggested fix is
unchanged: one request-scoped or pool-level deadline covers it.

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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open. `handler_test.go` still covers only `RequireAuth` and the member routes; sign-up, login, and logout have no `httptest` case.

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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open. `internal/server` still has no test file.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 16,
target e4d4acf): still open, narrower; P3 stands. The package now has
`cors_test.go`, which drives the full handler from `New`
(`go test -cover ./internal/server/` reports 61.6%): `/healthz` 200, the
catch-all `404 not_found`, and a non-empty `X-Request-Id` are now covered.
Still untested: `/readyz` 200 and `503 not_ready`, `recoverPanic` (the JSON
`500` and the `http.ErrAbortHandler` re-panic), and a client-sent
`X-Request-Id` being replaced. Feature 16 adds one contract line that depends
on the untested panic path: "a `500` written by `recoverPanic` keeps the CORS
headers already set". It holds by reading (the CORS headers are set on the
shared header map before the routes run, and `recoverPanic` writes through
the same writer), but no test asserts it. When the panic case is added, send
it with an allowed `Origin` and assert `Access-Control-Allow-Origin` on the
`500`. The file reference moved: `handleReadyz` is now at server.go:105-113
and the chain at :51.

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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open. `TestMemberRoutes` still has no store-failure case. The book package now has the equivalent test (`TestRoutesStoreError`), which can serve as the pattern.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 17,
target 049f94a): still open; P3 stands. `TestMemberRoutes`
(handler_test.go:78) still has no store-failure case. Feature 17's
`TestCurrentMemberRoute` adds a "store failure" case (handler_test.go:300)
that asserts `500`, code `internal`, and that the injected error text is not
in the body, but only for `GET /v1/users/me`, whose handler calls
`internalError` directly and never reaches the `writeServiceError` default
branch (now handler.go:249). The injection it uses (`fakeStore.getUserErr`)
is specific to `GetActiveUser`; the same pattern on `ListActiveUsers` and
`ChangeMember` would close this.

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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still unverified. `ChangeMember` still runs `LockActiveAdmins` and `GetActiveUserForUpdate` as two statements (store.go:149-155); not reproduced.

### F-10 [P3] open - Book catalog has no recorded evidence for its SQL find-or-create path

**File:** blueprint/history/features/03-book-catalog.md (the spec was archived by /complete; originally current-feature.md:168)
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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open, lowered
P2 -> P3. Evidence now exists for the SQL itself: during /implement, the
builder applied 00001_initial_schema.sql to a throwaway `postgres:17`
container (the same image Compose uses) and ran the queries.sql statements
by hand. The first insert returned the row, `RAYUELA` / `julio cortázar`
returned 0 rows from the expression `on conflict` target, and the
`GetBookByKey` predicate returned the original row. That run was by the
builder, and it is recorded here, not in the archived spec. Still missing: an
end-to-end HTTP run through `PgStore` (the `pgx.ErrNoRows` fallback, 201 then
200 with the same id). Close after the Try-it-now steps in the archive are run
and the result is recorded here.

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
**Resolution:** Re-examined 2026-11-26 by /audit (scope: full): still open; unchanged since the feature 3 merge.
Re-examined 2026-12-01 by /audit (scope: current, Feature 19, builder session): still open; P3 stands. The new `PgStore.SetCover` (store.go:64) adds one more single-statement call on the bare request context.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 19,
target b0765fe): still open; P3 stands. Confirmed by reading:
`SetBookCover` runs at store.go:69 with the caller's context and no
`context.WithTimeout`. It is one primary-key `update ... returning` outside
a transaction, so a stalled call holds one pool connection and one row lock
on that book, which no other statement in the codebase waits for except
another cover change.

### F-12 [P3] open - Several foreign keys have no supporting index

**File:** internal/database/migrations/00001_initial_schema.sql:61
**Found:** 2026-11-26 by /audit (scope: full; lens: performance)
**Why it matters:** coding-standards.md (Database) says "Index every foreign
key". These have no index that leads with the referencing column:
`books.created_by` (:61), `book_files.uploaded_by` (:76),
`proposals.book_id` (:95; only the partial `proposals_one_open_per_book`
and `unique (id, book_id)` touch it), `club_readings.created_by` (:143),
`meetings.created_by` (:157), `attendances.confirmed_by` (:171),
`comments.user_id` (:184), and `ratings.user_id` (:196; the PK leads with
`book_id`). Today's impact is nil: users and books are never hard-deleted,
so no parent-side FK check scans these tables, and the tables are tiny. It
matters once a feature queries by one of these columns. The likely ones are
proposals by book for Feature 4 or 8 (non-`reading_proposal` statuses get no
index help) and a member's comments or ratings for Features 11-13. Migration
00001 is already applied, so it cannot be edited.
**Suggested fix:** Add a new goose migration with the indexes that a feature
actually queries by, in the feature that first needs them. Start with
`proposals (book_id)` in Feature 4. Indexes on audit-only columns
(`created_by`, `uploaded_by`, `confirmed_by`) can wait or be accepted as
drift, since no query reads them and their parents are never deleted. Current
requirement lost: None.
**Resolution:** Re-examined 2026-11-26 by /audit independent (scope: current,
Feature 4): still open. Feature 4's only book-keyed query,
`GetOpenProposalForBook` (internal/proposal/queries.sql:9), filters on
`book_id = $1 and status = 'reading_proposal'`, which the partial unique index
`proposals_one_open_per_book` serves, so deferring `proposals (book_id)` to
Feature 8 as the spec decided adds no cost now.
Re-examined 2026-11-27 by /audit independent (scope: current, Feature 6,
target b36b90a): still open; unchanged. Feature 6 adds no book-keyed query.
Its vote queries filter `votes` by `(proposal_id, user_id)` or
`proposal_id`, which the `votes` primary key serves, and join `users` by
primary key.
Re-examined 2026-11-30 by /audit independent (scope: current, Feature 13,
target cf73073): still open; unchanged. Feature 13 is the first code to query
`ratings`, and both queries lead with `book_id` (`GetRatingTotals`,
internal/rating/queries.sql:15; `GetOwnScore`, :24), which the primary key
`(book_id, user_id)` serves. Nothing queries `ratings` by `user_id` alone.
Re-examined 2026-12-09 by /audit (scope: current, Feature 22): still open;
P3 stands. Feature 22 adds the query this finding anticipated:
`GetBookReviewability` (internal/rating/queries.sql:4,
internal/comment/queries.sql:4) runs `exists (... from proposals where
book_id = $1 and status in ('currently_reading', 'already_read'))` on every
rating write and every new comment. Neither partial proposals index covers
`already_read`, so it scans `proposals`. The table holds a few rows per book
for one club, so the cost is negligible; `proposals (book_id)` remains the
first index to add if the club's history grows.
Re-examined 2026-12-09 by /audit independent (scope: current, Feature 23,
target e8c13dc): still open; P3 stands, list shortened. Migration
`00005_ratings_user_id_index.sql` adds `ratings_user_id_idx` on
`ratings (user_id)`, so `ratings.user_id` is now covered and is the first
query by that column (`GetProfile`'s `books_rated` count,
internal/profile/queries.sql:12-14; store.go:27). The other columns listed above are
unchanged and still unindexed. The migration is a plain non-unique index, so
existing rows cannot make it fail. It has not been applied to the local
Compose database yet (read-only check: `goose_db_version` at 4, `ratings`
has only `ratings_pkey`), so `EXPLAIN` there still shows a seq scan on
`ratings` for the count until the API is rebuilt.
Re-examined 2026-12-10 by /audit independent (scope: current, Feature 25,
target c4608d7): still open; P3 stands, list changed. Migration 00007 drops
`club_readings`, so `club_readings.created_by` leaves the list, and adds
`proposals.picked_by` (00007_fold_readings_into_proposals.sql:9), an
audit-only FK to `users` with no index. No query filters by it, users are
never hard-deleted, and the suggested fix already lets audit-only columns
wait, so it joins the list rather than becoming a new finding.

### F-13 [P3] open - Proposal store database calls run without a deadline

**File:** internal/proposal/store.go:37
**Found:** 2026-11-26 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. The new `PgStore` runs `CreateProposalIfAbsent`
(store.go:37), `GetOpenProposalForBook` (store.go:53), and `GetProposal`
(store.go:65) on the bare request context. `http.Server.WriteTimeout` does not
cancel the handler context, so a stalled database holds the request and a pool
connection until the client disconnects. This is the same drift as open
findings F-04 (account) and F-11 (book), now repeated in a third package. Low
impact at the project's scale; no defect is reachable without a stalled
database.
**Suggested fix:** Fix together with F-04 and F-11, preferably once in shared
middleware or the server (a request-scoped `context.WithTimeout` with
`defer cancel()`) so every store is covered, rather than a third per-package
constant. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-26 by /audit (scope: current, Feature 4): still open;
store.go:37, :53, :65 unchanged at e25bdfb. Re-examined 2026-11-27 by /audit
independent (scope: current, Feature 5, target 96cf652): still open. Line
references moved: `FindOrCreate` now runs `Begin` (store.go:41),
`CreateProposalIfAbsent` (:49), `xp.Award` (:57), `GetOpenProposalForBook`
(:75) and `Commit` (:87) inside one transaction on the bare request context;
`Get` is at :102. The transaction also holds the `proposals_one_open_per_book`
index entry until commit, so a stalled database now also blocks a concurrent
proposal for the same book. The suggested fix is unchanged.
Re-examined 2026-11-27 by /audit (scope: current, Feature 6, uncommitted on
`feature/voting`): still open, and wider. `FindOrCreate` now also runs
`InsertVote` and `GetProposalWithVotes` before `Commit`. The new `setVote`
transaction (`Vote`/`Unvote`) runs `GetProposalStatusForShare`, which takes a
`FOR SHARE` row lock, then the vote write and the read-back, all on the bare
request context. The duplicate path's `GetOpenProposalForBook` is now also
`FOR SHARE`. A stalled database therefore also holds a share lock on the
proposal row, which would block a future status `UPDATE` (Feature 7) on that
proposal. The suggested fix is unchanged: one request-scoped deadline covers
all stores.
Re-examined 2026-11-27 by /audit independent (scope: current, Feature 6,
target b36b90a): still open, as described above. Current line references:
`FindOrCreate` begins at store.go:42 and commits at :96, `Get` queries at
:111, and `setVote` begins at :142 and commits at :166, all on the bare
request context.
Re-examined 2026-11-27 by /audit independent (scope: current, Feature 7,
target 7c437c1): still open. `FindOrCreate` now begins at store.go:45, runs
its insert-then-lookup loop (up to three attempts) at :57-79, and commits at
:112; `setVote` begins at :158. All still use the bare request context. The
status `UPDATE` this entry anticipated now exists (`internal/reading`), so a
stalled vote or duplicate-proposal transaction now blocks an admin's pick of
that proposal, and the reverse. See F-18 for the same drift in the new
package.

### F-14 [P3] open - Proposal store has no end-to-end evidence through PgStore

**File:** internal/proposal/store.go:36
**Found:** 2026-11-26 by /audit (scope: current; lens: tests)
**Why it matters:** The feature's core rules live in `PgStore.FindOrCreate`:
the `pgx.ErrNoRows` -> `GetOpenProposalForBook` fallback that turns a
duplicate into `200` with the same id (store.go:49-58), the `23503` /
`proposals_book_id_fkey` mapping to `404 book not found` (store.go:46), and
the `pgtype.Text` <-> `*string` conversions that make a blank pitch `null`
(store.go:75-95). Unit tests exercise a hand-written fake whose dedup and
book-existence logic is Go maps (proposal_test.go:12-56), not this code. The
only evidence is the builder's hand-run SQL on a throwaway `postgres:17`,
recorded in the spec's step 4, which proves the statements and the constraint
name but not the Go mapping around them. The spec's live HTTP smoke test was
not run. No defect is confirmed by inspection; a mismatch would surface as
`500`s on duplicates or unknown books, not data loss. Same gap class as F-10
for the book catalog.
**Suggested fix:** Run the `## Try it now` steps from the /implement handoff
(they will be archived with the feature) against `docker compose up --build`:
201 for member A, 200 with the same body for member B, 404 for an unknown book.
Record the result here, then close. No code change. Current requirement lost:
None.
**Resolution:** Re-examined 2026-11-27 by /audit independent (scope: current,
Feature 5, target 96cf652): still open, and wider. `FindOrCreate`
(store.go:40-91) now also owns the transaction, the proposer's XP award, and
the rollback on award failure. Feature 5's spec records hand-run SQL on a
throwaway `postgres:17`, which proves the statements, the
partial-index no-op, and the append-only trigger, but not the Go
transaction. The live smoke test was not run. Closing this now also requires
the Feature 5 Try-it-now check: exactly one `proposal_created` row with 2
points in `xp_events` after a 201 followed by a 200.
Re-examined 2026-11-27 by /audit (scope: current, Feature 6): still open, but
narrower. Feature 6's live check (recorded in current-feature.md, Build
evidence) ran through the rebuilt api container against local Postgres 17.
It produced HTTP evidence through `PgStore.FindOrCreate`: member A got `201`
and member B a `200` with the same id, `proposed_by`, and pitch. `xp_events`
grew by exactly one row across that 201 + 200. `Get` also returned the stored
proposal. That covers the conflict fallback, the transaction, and the
Feature 5 one-award check. Still not observed through HTTP:
- `404 book not found` for an unknown book id (the `23503` /
  `proposals_book_id_fkey` mapping);
- a blank pitch round-tripping as `null` (the `pgtype.Text` conversion).

The builder ran that check, not an independent reviewer. Close this after
those two requests are observed.
Re-examined 2026-11-27 by /audit independent (scope: current, Feature 6,
target b36b90a): still open. The independent reviewer did not start Docker or
a database, so it observed no HTTP run of its own. The two gaps above are
still unobserved (the `23503` mapping is at store.go:73 and the pitch
conversion at store.go:172-193). The Feature 6 additions to `FindOrCreate`
(`InsertVote` and `GetProposalWithVotes` at store.go:89-95) are covered by
the builder's recorded live check.

### F-15 [P3] open - Award's rows-to-awarded mapping has no unit test

**File:** internal/xp/xp.go:59
**Found:** 2026-11-27 by /audit independent (scope: current; lens: tests)
**Why it matters:** `xp_test.go` covers only the zero-points guard. The rest of
`Award` has no test: the `rows == 1` mapping that decides `awarded`
(xp.go:59), which `FindOrCreate` treats as a bug when it returns false
(store.go:67), and the wrapping of a database error (xp.go:57). The spec says
the SQL and the transaction need a database, but this boundary mapping does
not. `Award` calls only `Exec` on the `pgx.Tx` it receives (through
`xpdb.New(tx)`). So a regression such as `rows > 0` mistyped as `rows == 0`
would turn every new proposal into a `500` and still pass
`go test ./...`. coding-standards.md (Core rules) puts boundary mapping in the
test scope. Low impact: the code is correct by inspection.
**Suggested fix:** In `xp_test.go`, add a small fake that embeds `pgx.Tx` and
overrides only `Exec`. Return `pgconn.NewCommandTag("INSERT 0 1")`, then
`"INSERT 0 0"`, then an error. Make it table-driven: `awarded == true`,
`awarded == false` with no error, and a wrapped error that `errors.Is`
matches. No new dependency and no database. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-27 by /audit (scope: current, Feature 5): still open;
confirmed xp_test.go has only TestAwardRejectsZeroPoints.
Re-examined 2026-11-27 by /audit independent (scope: current, Feature 10,
target f721180): still open. `xp_test.go` is unchanged by Feature 10; the
`rows == 1` mapping is now at xp.go:72. See F-29 for the same gap in the new
`Reverse`.

### F-16 [P3] open - A member can earn proposal XP repeatedly by adding new books

**File:** internal/proposal/store.go:56
**Found:** 2026-11-27 by /audit (scope: current; lens: security)
**Why it matters:** Any authenticated member can `POST /v1/books` (feature 3,
any member adds books) and then propose each new book, earning 2 XP per
proposal (`xp.ProposalCreatedPoints`). The one-award-per-source index stops
repeat payouts for one proposal, but nothing limits awards across many new
books. The spec's Data / contracts line "it cannot be farmed"
(current-feature.md:224-226) covers only re-proposing the same already-read
book, so it reads broader than the behavior. Impact is nil today: nothing
displays XP until Feature 11, it is one friends' club, and admins can remove
members. It matters once levels are visible. Raised as a product question by
the feature 5 independent review (Remaining risk).
**Suggested fix:** A user decision, not an automatic repair. Either accept it
for a small trusted club (record the reason here), or decide a rule in
Feature 11's spec before levels ship (for example, award proposal XP only when
a proposal is picked, or cap proposal awards per member per period). Do not
change feature 5's shipped behavior without that decision. Current
requirement lost: None.
**Resolution:**

### F-17 [P3] open - Service.Create doc comment still says a duplicate returns the proposal unchanged

**File:** internal/proposal/proposal.go:78
**Found:** 2026-11-27 by /audit independent (scope: current; lens: quality)
**Why it matters:** Feature 6 makes a duplicate proposal record the caller's
vote. The `Store.FindOrCreate` doc (proposal.go:51-55), the `PgStore`
comment, and `openapi.yaml` were updated to say so. `Service.Create` still
says it "returns the book's existing open proposal unchanged (created
false)". The duplicate path now writes a vote and returns a changed
`vote_count` and `voted`. A reader of the service layer would expect a
read-only duplicate. Documentation drift only. The behavior is correct and
tested (`TestCreateDuplicateKeepsOriginal`, `TestCreateRouteDuplicate`).
**Suggested fix:** Reword the comment, for example "or returns the book's
existing open proposal with callerID's vote added (created false)". No
behavior change. Current requirement lost: None.
**Resolution:** Re-examined 2026-12-01 by /audit independent (scope: current,
Feature 18, target f62eb6d): still open; P3 stands. Feature 18 edited this
file (the new `ProposedByName` field) but not the comment, which now sits at
proposal.go:81-82 and still says "unchanged (created false)".

### F-18 [P3] open - Reading store database calls run without a deadline

**File:** internal/proposal/reading_store.go:25 (was internal/reading/store.go:38)
**Found:** 2026-11-27 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. The new `PgStore` runs `StartFromProposal` (store.go:38),
`StartFromBook` (:71), `Finish` (:159) and `Get` (:199) on the bare request
context. The three write paths hold a `FOR UPDATE` lock on a proposal row
(queries.sql:28, :36, :43) and, after the status update, the single
`proposals_one_currently_reading` index entry until commit. A stalled database
therefore holds a pool connection, blocks every vote on that proposal, and
blocks any other admin's start, until the client disconnects. This is the same
drift as open findings F-04, F-11 and F-13, repeated in a fourth package. Low
impact at the project's scale; nothing is reachable without a stalled
database.
**Suggested fix:** Fix together with F-04, F-11 and F-13, preferably once in
shared middleware or the server (a request-scoped `context.WithTimeout` with
`defer cancel()`), so every store is covered. Current requirement lost: None.
**Resolution:** Re-examined 2026-12-10 by /audit independent (scope: current,
Feature 25, target c4608d7): still open; P3 stands. Feature 25 moved the code
into `internal/proposal/reading_store.go` and deleted `internal/reading`.
`StartFromProposal` (:25), `StartFromBook` (:54) and `Finish` (:129) still
begin their transactions on the bare request context and hold the same
`FOR UPDATE` row lock and `proposals_one_currently_reading` index entry until
commit. `Get` is gone (`GET /v1/proposals/{id}` uses the proposal store, see
F-13).

### F-19 [P3] open - Reading store's lock and race paths have no automated or independent evidence

**File:** internal/proposal/reading_store.go:25 (was internal/reading/store.go:37)
**Found:** 2026-11-27 by /audit independent (scope: current; lens: tests)
**Why it matters:** The feature's core rules live in SQL and `PgStore`: the
row locks, the `23505` / `proposals_one_currently_reading` mapping to
`reading_in_progress` (store.go:225), and the two-table transactions. Unit
tests use a hand-written fake, as the spec allows. The only evidence is the
builder's sequential live check recorded in the spec (Build evidence), which
covers every status branch and the unique-index mapping once (step 4), but no
concurrent request. Not observed by anyone: two starts racing, a start racing
a vote (`FOR UPDATE` against `FOR SHARE`), a start racing a finish, and the
`FindOrCreate` retry in `internal/proposal/store.go:57-79`, which needs a pick
to land between its two statements. The independent reviewer did not start
Docker or a database. By inspection no defect was found: each transaction
locks at most one proposal row before writing, every unique-violation path
returns without running another statement in the aborted transaction, and no
lock cycle exists against the vote or `FindOrCreate` paths. Same gap class as
F-10 and F-14.
**Suggested fix:** No code change required now. When integration tests are
opted in (coding-standards.md, Testing in Go), add cases against a real
Postgres for: two concurrent picks of different proposals (one `201`, one
`409`), a pick during an open vote transaction, and a duplicate proposal
racing a pick (still `201` or `200`, never `500`). Until then, record any
manual two-session psql run of those interleavings here. Current requirement
lost: None.
**Resolution:** Re-examined 2026-12-10 by /audit independent (scope: current,
Feature 25, target c4608d7): still open; P3 stands. The transactions moved to
`internal/proposal/reading_store.go` and are now one-table: a pick is one
`UPDATE` of status plus picked fields (`PickProposal`), a direct add is one
`INSERT` (`CreatePickedProposal`), and finish is one `UPDATE`
(`FinishProposal`) after `GetProposalForUpdate`. By inspection the lock
shape is unchanged (one proposal row locked before any write; every
unique-violation path returns without another statement in the aborted
transaction; `isReadingInProgress` still matches
`proposals_one_currently_reading`, :181). The finish handler tests now run
against a fake whose `Finish` re-implements the store's status switch and
date check (reading_test.go:56-80), so `PgStore.Finish`'s own ordering is
covered only by inspection. No concurrent interleaving was observed by
anyone; see F-62 for the sequential evidence gap.

### F-20 [P3] open - openapi.yaml does not state that invalid JSON is answered before the admin check

**File:** openapi.yaml:348
**Found:** 2026-11-27 by /audit independent (scope: current; lens: quality)
**Why it matters:** The spec's In scope says the `403` check "comes before
body validation results are returned". The handlers decode the body first
(handler.go:63 for start, :96 for finish), so a non-admin who sends malformed
JSON, an unknown field, or an id as a JSON number gets `400 invalid_json`,
not `403`. `PUT /v1/readings/{id}/finished` also answers a malformed path id
with `404` before the admin check (handler.go:90). The spec's Build evidence
records the first deviation and says both clarifications are "documented in
`openapi.yaml`", but only the JSON-number rule is there (openapi.yaml:370).
Neither operation's description nor the shared `Forbidden` response says a
non-admin can get `400` or `404` instead of `403`. Nothing is exposed: the
`400` and `404` reveal no data and no write happens. It is documentation
drift between the spec's claim and the contract file.
**Suggested fix:** Add one sentence to both operation descriptions, for
example "A body that is not valid JSON is answered with `400` before the
admin check; a non-admin with a well-formed request always gets `403`." Or
correct the spec's Build evidence line. No behavior change. Current
requirement lost: None.
**Resolution:** Re-examined 2026-12-10 by /audit independent (scope: current,
Feature 25, target c4608d7): still open, narrower; P3 stands. The finish
route is now `PUT /v1/proposals/{id}/finished`, and its description
(openapi.yaml:729-739) now says a non-positive-integer path id is `404`
"checked before the admin check". Neither `startReading` (openapi.yaml:661)
nor `finishReading` says that invalid JSON is answered with `400` before the
admin check; the handlers still decode first (internal/proposal/handler.go:118
and :151).

### F-22 [P3] open - Proposal fake store comment still says Feature 7 is in the future

**File:** internal/proposal/proposal_test.go:51
**Found:** 2026-11-27 by /audit (scope: current; lens: quality)
**Why it matters:** The comment on `setStatus` reads "moves a proposal to
status, as Feature 7 will". Feature 7 now does this in
`internal/reading/store.go`, so the comment points a reader at work that is
already built. Feature 7 replaced the matching "revisit in Feature 7" comment
in `internal/proposal/store.go` but missed this one. Comment drift only.
**Suggested fix:** Reword to "moves a proposal to status, as picking or
finishing a reading does". Current requirement lost: None.
**Resolution:** Re-examined 2026-12-01 by /audit independent (scope: current,
Feature 18, target f62eb6d): still open; P3 stands. Feature 18 edited this
file (the fake's `memberName`) but not the comment, now at
proposal_test.go:57.
Re-examined 2026-12-10 by /audit independent (scope: current, Feature 25,
target c4608d7): still open; P3 stands. Feature 25 edited this file (the
fake's start/finish fields) and moved picking and finishing into this same
package (`reading_store.go`), but the comment, now at proposal_test.go:66,
still says "as Feature 7 will".

### F-26 [P2] open - The attendance transactions that award and reverse XP have never been executed against a database

**File:** internal/attendance/store.go:29
**Found:** 2026-11-27 by /audit independent (scope: current; lens: tests)
**Why it matters:** Everything that moves points in this feature lives in
`PgStore.Confirm` (store.go:29-85), `PgStore.Unconfirm` (:90-128),
`xp.Reverse` (internal/xp/xp.go:81) and the SQL behind them
(`InsertReversal`, internal/xp/queries.sql:8; `CreateAttendanceIfAbsent`,
`DeleteAttendance`, `LockMeeting`, internal/attendance/queries.sql). No test
runs any of it: the unit tests use a fake store that, by its own comment,
"does not model XP" (attendance_test.go:20-23), and
`go test -cover ./internal/attendance/` reports 52.2% with `store.go`
unexercised. The spec's Testing section says this part "is checked only by
sqlc compiling the queries" and asks `/check` to run confirm, confirm again,
un-confirm, un-confirm again, confirm again against `docker compose up
--build` and read `xp_events` after each. The spec records no such run (it has
no build-evidence section), this review request has Check not required, and
the independent reviewer was not allowed to write to a database. So the
`insert ... select ... on conflict (reverses_event_id) do nothing` arbiter
inference, the negated points, the rollback of the delete when `Reverse`
reports false, and the `pgx.ErrNoRows` fallbacks are verified by reading only.
By inspection no defect was found: the award and the attendance insert share
one transaction, as do the delete and the reversal; `Award` false and
`Reverse` false both return before `Commit`, so the deferred rollback undoes
the row change; the reversal row has a non-null `reverses_event_id`, so it
never collides with `xp_events_one_award_per_source`; and
`reverses_event_id` is a plain unique column, which the conflict target can
infer. Same gap class as F-14, F-19 and F-24, rated higher because this is the
first path that reverses ledger rows.
**Suggested fix:** No code change. Before `/complete`, run the spec's sequence
through the API against a local Postgres and record here the `xp_events` rows
seen after each call: +10, nothing, -10 with `reverses_event_id` set to the
award's id, nothing, then a new +10 for a new attendance id. Then close.
Current requirement lost: None.
**Resolution:** Re-examined 2026-11-27 by /audit (scope: current; all lenses, builder session): still open. Partial evidence exists that the earlier review could not see: during `/implement` the builder ran the feature's SQL statements by hand in `psql` against the local Compose database, inside one transaction that was rolled back (`LockMeeting`, `ActiveUserExists`, `CreateAttendanceIfAbsent`, `InsertAward`, `DeleteAttendance`, `InsertReversal`). Observed: the award row +10; a second `CreateAttendanceIfAbsent` returned no row and `confirmed_by` kept its first value; the delete returned the attendance id; `InsertReversal` wrote -10 with `reverses_event_id` set to the award's id; a second `InsertReversal` wrote nothing; the two rows summed to 0; nothing remained after the rollback. That confirms the SQL and the `on conflict (reverses_event_id)` arbiter. It does not cover `PgStore` (transaction wiring, the `pgx.ErrNoRows` branches, the rollback when `Award` or `Reverse` reports false) or the HTTP routes, which have still never run against a database. The suggested API run remains the way to close this.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 18,
target f62eb6d): still open, slightly wider; P2 stands. Feature 18 rewrote
the statement at the centre of this entry: `CreateAttendanceIfAbsent` is now
a `with ... returning` CTE joined to `users` (internal/attendance/queries.sql:12-25),
and `Confirm` converts the `GetAttendance` row type on the already-confirmed
path (store.go:73-77). So the builder's hand-run SQL recorded above no longer
matches the shipped insert text. By reading, the behaviour is kept: a conflict
makes the CTE return no row, the inner join then yields no row, and pgx
reports `pgx.ErrNoRows` as before; a new row always joins, because
`attendances.user_id` is `not null references users (id)` and no query
hard-deletes a user. The reviewer did not start a server or query the
database. See F-47.
Re-examined 2026-12-10 by /audit independent (scope: current, Feature 24,
target ae54cb5): still open; P2 stands. Feature 24 changes `PgStore.Confirm`
(store.go:38-53: `LockProposal` now returns the status and a
`reading_proposal` status returns `ErrProposalNotPicked` after the member
check) and moves every attendance statement from `meeting_id` to
`proposal_id`. Partial independent evidence, inside one `begin ... rollback`
on the local Compose database (no row inserted, so no identity sequence
advanced; the database was confirmed unchanged afterwards): migration 00006's
Up applied cleanly; `LockProposal` returned `already_read`,
`reading_proposal`, and no row for an unknown id; `ProposalExists` returned
true; `EXPLAIN` of `CreateAttendanceIfAbsent` showed `Conflict Arbiter
Indexes: attendances_one_per_member`; `ListAttendancesByProposal` uses that
constraint's index. `sqlc diff` reports the generated code matches. Still
never run: `PgStore` itself through pgx, the award and reversal writes, and
the HTTP routes.

### F-27 [P3] open - Attendance store database calls run without a deadline

**File:** internal/attendance/store.go:30
**Found:** 2026-11-27 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. The new `PgStore` runs `Confirm` (store.go:30), `Unconfirm`
(:91) and `List` (:133, :140) on the bare request context. Both write paths
hold a `FOR UPDATE` lock on the meeting row (queries.sql:7) until commit, so a
stalled database holds a pool connection, blocks every other attendance change
on that meeting, and blocks an admin's edit of that meeting (`UpdateMeeting`,
internal/meeting/queries.sql:27) until the client disconnects. This is the
same drift as open findings F-04, F-11, F-13, F-18 and F-23, repeated in a
sixth package. Low impact at the project's scale; nothing is reachable without
a stalled database.
**Suggested fix:** Fix together with F-04, F-11, F-13, F-18 and F-23,
preferably once in shared middleware or the server (a request-scoped
`context.WithTimeout` with `defer cancel()`), so every store is covered.
Current requirement lost: None.
**Resolution:** Re-examined 2026-12-01 by /audit independent (scope: current,
Feature 18, target f62eb6d): still open; P3 stands. `Confirm` (store.go:30),
`Unconfirm` (:92) and `List` (:134, :141) still use the bare request context.
Feature 18 adds one primary-key join to `users` inside the same statements,
with no new lock and no new statement.
Re-examined 2026-12-10 by /audit independent (scope: current, Feature 24,
target ae54cb5): still open; P3 stands. `Confirm` (store.go:30), `Unconfirm`
(:99) and `List` (:141, :148) still use the bare request context. The
`FOR UPDATE` lock is now on the proposal row, so a stalled database while it
is held also blocks votes (`FOR SHARE`) and a reading finish (`FOR UPDATE`)
on that proposal, as the spec accepts; same low impact.

### F-28 [P3] unverified - A confirm can deadlock with a concurrent admin change to the same member

**File:** internal/attendance/store.go:49
**Found:** 2026-11-27 by /audit independent (scope: current; lens: performance)
**Why it matters:** The attendance insert is the first statement in the
codebase whose foreign keys reference two different `users` rows (`user_id`
and `confirmed_by`). Postgres checks each with a `FOR KEY SHARE` row lock, the
member first and then the confirming admin (constraint order in
00001_initial_schema.sql:170-171). `account.ChangeMember` takes `FOR UPDATE`,
which conflicts with `FOR KEY SHARE`, on every active admin and then on its
target (internal/account/store.go:149-154). Constructed interleaving, with
admin X confirming member M while another admin removes, promotes or demotes
M: the member change locks the admins, including X; the confirm takes its key
share on M and then waits for X; the member change then asks for M and waits
for the confirm. Postgres aborts one side after `deadlock_timeout` (`40P01`)
and that caller gets `500 internal`. Data stays correct: the aborted
transaction rolls back whole, so no attendance exists without its award, and
both requests are safe to retry. The meeting lock plays no part in the cycle.
It needs two admin requests about the same member within milliseconds and was
not reproduced; the lock order of the two foreign-key checks was derived from
the schema, not observed. Related to F-09.
**Suggested fix:** No change needed at this scale; a retry succeeds. If it is
ever observed, either lock the two user rows in the same order as
`ChangeMember` before the insert, or (better, together with F-09) change
`LockActiveAdmins` and `GetActiveUserForUpdate` to `FOR NO KEY UPDATE`, which
still serialises admin changes but does not conflict with foreign-key checks
anywhere in the codebase. Current requirement lost: None.
**Resolution:** Re-examined 2026-12-10 by /audit independent (scope: current,
Feature 24, target ae54cb5): still unverified; P3 stands. The attendance
insert still checks `user_id` and `confirmed_by` foreign keys against `users`
(migration 00006 adds the `proposal_id` key last, and that row is already
locked `FOR UPDATE` by the same transaction), and `ChangeMember` is unchanged,
so the constructed cycle is the same with the proposal lock in place of the
meeting lock. Not reproduced.

### F-29 [P3] open - Reverse's rows-to-reversed mapping has no unit test

**File:** internal/xp/xp.go:91
**Found:** 2026-11-27 by /audit independent (scope: current; lens: tests)
**Why it matters:** `PgStore.Unconfirm` treats `Reverse` reporting false as a
bug and rolls the delete back (internal/attendance/store.go:118-123). The
`rows == 1` mapping that decides it (xp.go:91) and the error wrapping (:89)
have no test: `xp_test.go` is unchanged by this feature, although the spec's
Files / areas list names it, and `go test -cover ./internal/xp/` reports
20.0%. A regression such as `rows == 0` would turn every un-confirm of a
confirmed member into a `500` (leaving the attendance and its XP in place)
and still pass `go test ./...`. This boundary mapping needs no database. Same
class as F-15 for `Award`; correct by inspection.
**Suggested fix:** Fix together with F-15: one table-driven test with a small
fake that embeds `pgx.Tx` and overrides `Exec`, returning
`pgconn.NewCommandTag("INSERT 0 1")`, `"INSERT 0 0"`, and an error, asserting
`true`, `false` with no error, and a wrapped error for both `Award` and
`Reverse`. No new dependency. Current requirement lost: None.
**Resolution:**

### F-30 [P3] open - Profile store database call runs without a deadline

**File:** internal/profile/store.go:26
**Found:** 2026-11-27 by /audit (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. `PgStore.Get` runs `GetProfile` on the bare request
context, like every other store in the project. `http.Server.WriteTimeout`
does not cancel the handler context, so a stalled database holds the request
and one pool connection until the client disconnects. The query takes no row
locks, so it cannot block writers; impact is limited to the held connection.
Same drift as F-04, F-11, F-13, F-18, F-23 and F-27.
**Suggested fix:** Fix together with the other deadline findings, in one
place (for example a per-request timeout applied where the handlers call the
services), rather than store by store. Current requirement lost: None.
**Resolution:** Still open. Re-examined 2026-11-27 by the independent review
of 35fde1f: confirmed by reading `store.go` and `handler.go` (no
`context.WithTimeout` on the path); P3 stands, matching the sibling stores.
Re-examined 2026-12-09 by /audit independent (scope: current, Feature 23,
target e8c13dc): still open; P3 stands. Feature 23 only adds the
`BooksRated` mapping (store.go:38); `GetProfile` still runs on the bare
request context. The added correlated count does not change the impact.

### F-31 [P3] open - Profile store has no automated evidence; the query was only run by hand

**File:** internal/profile/store.go:26
**Found:** 2026-11-27 by /audit (scope: current; lens: tests)
**Why it matters:** The unit tests use a fake store, and
`go test -cover ./internal/profile/` reports 78.8% with `store.go`
unexercised, so the join to `user_xp`, the attendance count, the
removed-member filter, and the `pgx.ErrNoRows` to `ErrNotFound` mapping have
no automated test. Partial evidence exists: during `/implement` the builder
ran the query text read-only in `psql` against the local Compose database. It
returned active members with their XP totals (4, 2, 2, 0) and returned no row
for a removed member and for an unknown id. `EXPLAIN` in this audit shows the
`u.id` filter pushed into the `user_xp` view and index scans on `users_pkey`,
`xp_events_user_idx` and `attendances_user_id_idx`. Not observed: a member
with `meetings_attended` above 0 (every local member has none), the Go store
through pgx, and the route over HTTP. Same gap class as F-14, F-19, F-24 and
F-26; lower risk here because the feature only reads.
**Suggested fix:** No code change for this feature. When the API is rebuilt
locally, call `GET /v1/users/{id}/profile` for a member with a confirmed
attendance and record the body here. Longer term, one opt-in integration test
package behind a build tag would close this whole class. Current requirement
lost: None.
**Resolution:** Still open. Re-examined 2026-11-27 by the independent review
of 35fde1f; P3 stands. Independent read-only evidence from the local Compose
database (inside `begin transaction read only`): `EXPLAIN` of the query text
gives the same plan shape (the id filter reaches the `user_xp` view; index
scans on `users_pkey`, `xp_events_user_idx`, `attendances_user_id_idx`), and
the join returns 0 rows for the 4 removed users. Still not observed: a member
with `meetings_attended` above 0 (the local `attendances` table is empty), the
Go store through pgx, and the route over HTTP. The API container running
locally predates this feature (an unauthenticated request to the route got
the catch-all 404, not the middleware's 401), so no HTTP evidence exists for
the target commit.
Re-examined 2026-12-09 by /audit independent (scope: current, Feature 23,
target e8c13dc): still open; P3 stands. Feature 23 adds `books_rated` to the
query and the store mapping; unit tests cover it only through the fake store
(`TestGetKeepsStoreFields`, `TestProfileRoute`). The spec's Testing section
says the SQL count is not covered automatically and records no manual run.
Independent read-only evidence (psql with
`default_transaction_read_only=on` against the local Compose database): the
new count subquery runs on the current schema and returns 1 for the one
member who has a rating and 0 for the others; `EXPLAIN` of the full
`GetProfile` text still shows index scans on `users_pkey`,
`xp_events_user_idx` and `attendances_user_id_idx`, and a seq scan on
`ratings` because migration 5 is not applied there yet. The generated
`profiledb` SQL matches `queries.sql` byte for byte in the diff, and
`BooksRated` is scanned as `int64`. Still not observed: the Go store through
pgx, the route over HTTP, and migration 5 applied by goose.

### F-32 [P3] open - No test registers all handlers on one mux, so a route conflict shows only at startup

**File:** main.go:67
**Found:** 2026-11-27 by /audit (scope: current; lens: tests)
**Why it matters:** `http.ServeMux` panics at registration when two patterns
conflict. Eight packages now register routes on the same mux (main.go:67-76),
and three of them share the `/v1/users/`, `/v1/readings/` and `/v1/meetings/`
prefixes across packages. Each package tests only its own routes. The new
`TestRouteDoesNotConflictWithAccountRoutes` (internal/profile/handler_test.go)
guards the profile route by copying the account patterns as string literals,
so it will not notice if the account routes change. `main.go` has no test and
`internal/server` has none either (F-07), so a conflict introduced by a later
feature would pass Verify and crash the binary when it starts. No conflict
exists today: the current patterns were checked by reading and the copied
set registers cleanly.
**Suggested fix:** Move the `register` closure in `main.go` into a small
function that takes the handlers, and add one test that calls every real
`Register` on one `http.NewServeMux()` with stub services. That replaces the
copied-pattern test. It touches `main.go` wiring, so do it as its own small
fix rather than inside this feature. Current requirement lost: None.
**Resolution:** Still open. Re-examined 2026-11-27 by the independent review
of 35fde1f; P3 stands. Every `mux.Handle`/`HandleFunc` pattern in the tree was
listed and read: `GET /v1/users/{id}/profile` is the only `GET` pattern under
`/v1/users/{id}/...`, the other `/v1/users/{id}` patterns use `PUT` or
`DELETE`, and the catch-all `/` is strictly more general, so no conflict or
shadowing exists at the target. The real combined registration was not
executed (the binary was not started).
Re-examined 2026-11-30 by /audit (scope: current, Feature 12; all lenses):
still open; P3 stands. Feature 12 adds four patterns, two of them under the
`/v1/books/{id}/` prefix that `internal/book` and `internal/proposal` also
use, and its tests register only its own routes. No conflict exists: the
binary built from the Feature 12 working tree started and served all four
routes in the feature's live check, which runs the real combined
registration once. Nothing automated repeats that.
Re-examined 2026-11-30 by /audit independent (scope: current, Feature 12,
target 374143c): still open; P3 stands. Every `mux.Handle` pattern under
`/v1/books` and `/v1/comments` was listed and read: `POST /v1/books`,
`GET /v1/books/{id}`, `POST /v1/books/{id}/proposals`, and the four new
comment patterns. No two share a method and path shape, so no conflict
exists at the target. The reviewer did not start the binary, so the combined
registration was not executed in this pass.
Re-examined 2026-11-30 by /audit independent (scope: current, Feature 13,
target cf73073): still open; P3 stands. Feature 13 adds
`PUT /v1/books/{id}/rating` and `GET /v1/books/{id}/rating`
(internal/rating/handler.go:28-29), a third package under `/v1/books/{id}/`.
All 33 registered patterns were listed and read: no other pattern has the
`/v1/books/{id}/rating` path, so no conflict exists at the target. The
package's tests register only its own two routes, and the reviewer did not
start the binary, so the combined registration was not executed in this pass.
Re-examined 2026-11-30 by /audit independent (scope: current, Feature 14,
target 8d73c59): still open; P3 stands. Feature 14 adds
`PUT /v1/books/{id}/files/{format}`, `GET /v1/books/{id}/files`, and
`GET /v1/books/{id}/files/{format}/download`
(internal/bookfile/handler.go:29-31), a fourth package under
`/v1/books/{id}/`. All ten `/v1/books` patterns were listed and read: no
other pattern has a `files` segment, so no conflict exists at the target.
The package's tests register only its own three routes, and the reviewer did
not start the binary, so the combined registration was not executed in this
pass.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 17,
target 049f94a): still open; P3 stands. Feature 17 adds `GET /v1/users/me`
(internal/account/handler.go:31), the first fixed segment under
`/v1/users/` and the first `GET` there besides the profile route. All 37
registered patterns were listed and read: `GET /v1/users/me` has two path
segments after `/v1` and `GET /v1/users/{id}/profile` has three, and the
other `/v1/users/{id}` patterns use `PUT` or `DELETE`, so no conflict
exists at the target. `TestCurrentMemberRoute` registers the real account
routes and confirms `DELETE /v1/users/me` still reaches `removeMember`. The
copied pattern list in `TestRouteDoesNotConflictWithAccountRoutes`
(internal/profile/handler_test.go:119-125) was not updated and now omits
`GET /v1/users/me`, the one account pattern closest to the profile route,
which shows the weakness this entry describes. The reviewer did not start
the binary, and the spec records no live run, so the combined registration
has not been executed for this target by anyone on record.
Re-examined 2026-12-01 by /audit independent (scope: current, Feature 19,
target b0765fe): still open; P3 stands. Feature 19 adds
`PUT /v1/books/{id}/cover` and `DELETE /v1/books/{id}/cover`
(internal/book/handler.go:31-32). All twelve `/v1/books` patterns were
listed and read: no other pattern ends in a `cover` segment, the other `PUT`
patterns under `/v1/books/{id}/` are `rating` and `files/{format}`, and no
other `DELETE` exists there, so no conflict exists at the target. The cover
tests register only the book package's routes. The reviewer did not start
the binary and the spec records that the API was not started, so the
combined registration has not been executed for this target.

### F-33 [P3] open - Comment store database calls run without a deadline

**File:** internal/comment/store.go:26
**Found:** 2026-11-30 by /audit (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound call,
database included, has a timeout. The five `PgStore` methods pass the request
context straight to the queries, and nothing bounds it: a stuck query holds a
pool connection until the client hangs up or the server's 30 s write timeout
closes the response. This is the same gap as F-04, F-11, F-13, F-18, F-23,
F-27 and F-30, repeated in the new package. Impact today is small: every
query is a single-row write or one indexed page of at most 101 rows.
**Suggested fix:** Fix it once for every store rather than per package, for
example a statement timeout on the pool in `internal/database`, as its own
small fix. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 12, target 374143c): confirmed, still open; P3 stands. All five
`PgStore` methods (store.go:26, :38, :54, :66, :78) and `requireBook` (:85)
pass the request context through with no `context.WithTimeout`. None holds a
transaction or an explicit row lock, so a stalled call costs one pool
connection and blocks no other writer.

### F-34 [P3] open - Comment store's SQL has only a one-off manual run as evidence

**File:** internal/comment/store.go:26
**Found:** 2026-11-30 by /audit (scope: current; lens: tests)
**Why it matters:** The unit tests run the service and handler against a fake
store, so the fake, not the SQL, decides which comments are live, who owns
them, and what an edit returns. The real queries (the two data-modifying
CTEs, the keyset page, the scoped update and soft delete) and the row
mapping in `toComment` were executed once, by hand, during /implement
against a throwaway database: add, list with `limit` and `cursor`, edit,
delete, repeated delete, and the 403 and 404 cases returned the documented
statuses, and the stored rows matched. That run is not repeatable and nothing
fails if a query regresses. Three paths had no run at all: a removed member's
comment staying listed with their name (the `users` join has no `deleted_at`
filter; checked by reading only), an admin who is not the author (unit tests
only), and `Update` matching no row after the owner check passed (a
concurrent delete; no unit test either, because the fake cannot interleave).
Same repo-wide gap as F-10, F-14, F-24, F-26 and F-31.
**Suggested fix:** Add a database test harness once, as its own work item,
and cover the stores there. Inside this package, a one-line hook on the fake
store would let a unit test cover the "deleted between check and update"
404. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 12, target 374143c): confirmed, still open; P3 stands.
`go test -cover ./internal/comment/` reports 76.4% with `store.go`
unexercised. The reviewer did not start Docker or a database, so the SQL has
no independent run; the builder's live run is not recorded in the spec
(step 5 is checked, but the spec has no evidence section), only here. By
reading, no defect was found: the generated SQL matches `queries.sql`; both
CTE queries return the written row joined to `users`; an update that matches
no row yields `pgx.ErrNoRows`, which store.go:68 maps to `ErrNotFound`; and
the Go trim and length rule is at least as strict as the
`length(btrim(body)) between 1 and 5000` check, so a validated body cannot
fail it.

### F-35 [P3] open - The comment list pages by id, but the book index is ordered by created_at

**File:** internal/comment/queries.sql:16
**Found:** 2026-11-30 by /audit (scope: current; lens: performance)
**Why it matters:** `ListCommentsByBook` filters `book_id = $1 and id > $2`
and sorts by `id`. The only supporting index is `comments_book_idx
(book_id, created_at)`, so Postgres can find the book's rows through it but
must then filter on `id` and sort them, reading every comment of the book
for each page. coding-standards.md (Database) asks for an index on the
columns a frequent query filters or sorts on. No measurement was taken, and
at this club's size the cost is negligible; it grows only with the number of
comments on one book.
**Suggested fix:** Leave it until a book has enough comments to matter. Then
add a new goose migration with an index on `comments (book_id, id)`
(optionally `where deleted_at is null`). Do not switch the page order to
`created_at`: the cursor would need two columns. Current requirement lost:
None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 12, target 374143c): confirmed by reading, still open; P3 stands.
`comments_book_idx (book_id, created_at)` (00001_initial_schema.sql:192) is
the only index besides the primary key, and the query filters and sorts on
`id`. No plan or timing was measured. Postgres may instead walk the primary
key in `id` order and filter by `book_id`, which is also unbounded for a book
with few comments in a large table.

### F-37 [P3] open - Rating store database calls run without a deadline

**File:** internal/rating/store.go:26
**Found:** 2026-11-30 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound call,
database included, has a timeout. `PgStore.Rate` (store.go:26) and
`PgStore.Totals` (:38) pass the request context straight to `BookExists`
(:62), `UpsertRating` (:31), `GetRatingTotals` (:42) and `GetOwnScore` (:48)
with no `context.WithTimeout`. A `PUT` runs five statements in a row
(`BookExists` twice, because `Service.Rate` calls `Rate` and then `Totals`),
so a stalled database holds the request and one pool connection until the
client disconnects. No statement runs in a transaction or takes an explicit
row lock, so nothing else is blocked. Same drift as F-04, F-11, F-13, F-18,
F-23, F-27, F-30 and F-33, repeated in a ninth store. Low impact at the
project's scale.
**Suggested fix:** Fix once for every store, not in this package: a
statement timeout on the pool in `internal/database`, or one request-scoped
`context.WithTimeout` with `defer cancel()` in shared middleware. Current
requirement lost: None.
**Resolution:** 2026-12-07 /audit independent (scope: current; Feature 21)
re-examined, status unchanged. `Totals`, `GetRatingTotals` and `GetOwnScore`
are gone. `PgStore.Reviews` (store.go:37) now passes the request context
to `BookExists` and `ListBookReviews` with no deadline, so a `PUT` runs four
statements instead of five. The spec lists deadlines as out of scope for
Feature 21. The drift is still present, and the low impact still holds.

### F-38 [P3] open - Rating SQL and the removed-member rule have no recorded evidence

**File:** internal/rating/store.go:26
**Found:** 2026-11-30 by /audit independent (scope: current; lens: tests)
**Why it matters:** The spec's Testing section says the "removed members are
not counted" rule and the SQL itself cannot be unit-tested and that step 5's
live check "is the only evidence", to be reported "as run or not run". Step 5
is checked and the spec is `verified`, but the spec records no result either
way (it has no evidence section), and this review request has Check not
required. The unit tests run a fake store in which, by its own comment,
"every user is active" (rating_test.go:19-21);
`go test -cover ./internal/rating/` reports 69.9% with `store.go`
unexercised. So nothing recorded shows the `users.deleted_at is null` join
(queries.sql:18-20), the `on conflict (book_id, user_id) do update` setting
`updated_at` (:8-10), or the `pgx.ErrNoRows` -> "not rated" branch
(store.go:50) ever ran against a database. The independent reviewer did not
start Docker or query a database. By reading, no defect was found: the
generated SQL matches `queries.sql`; the conflict target is the table's
primary key; an aggregate without `group by` always returns one row, so
`GetRatingTotals` cannot yield `pgx.ErrNoRows`; `coalesce(sum, 0)` and the
`::bigint` casts give `int64` fields; and the service limits the score to
1-10 before the `int16` conversion (store.go:31), inside the column's check.
Same gap class as F-10, F-14, F-24, F-26, F-31 and F-34.
**Suggested fix:** No code change. Before `/complete`, either record in the
spec or here what step 5's live run returned (in particular `count` and
`average` before and after marking one rater removed, and the stored
`ratings` row after a changed score), or record that it was not run. Longer
term, one opt-in integration test package would close this whole class.
Current requirement lost: None.
**Resolution:** 2026-12-07 /audit independent (scope: current; Feature 21)
re-examined, status unchanged. Feature 21 deleted `GetRatingTotals`,
`GetOwnScore` and the `pgx.ErrNoRows` branch. Both counting and the
removed-member rule now come from `ListBookReviews` (queries.sql:12-27).
The spec's step 4 now records a live run against a throwaway Postgres.
Before the removal it showed `count` 3 and `average` 5.3. After
`DELETE /v1/users/4` it showed `count` 2 and `average` 7, with the removed
member gone from `reviews`. A changed score (8 -> 9) moved `average` to 7.5.
So the gap this finding described now has recorded evidence. The stored
`updated_at` after a change was not observed. There is still no automated
test: `go test -cover ./internal/rating/` reports 70.3%, and `store.go`
(including `toReview`) is not exercised. The builder can mark this `fixed`
if the step 4 record is accepted as the promised evidence.

### F-39 [P3] open - Book file store database calls run without a deadline

**File:** internal/bookfile/store.go:25
**Found:** 2026-11-30 by /audit (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound call,
database included, has a timeout. `BookTitle` (:25), `SaveFile` (:37),
`ListFiles` (:59) and `StoragePath` (:79) pass the request context straight
to sqlc. The two Supabase calls are bounded (5 minutes and 10 seconds in
bookfile.go), but the database calls around them are not, and the upload
route extends the connection deadlines to 5 minutes (handler.go:69-72), so a
stalled database can hold an upload request for that long. No database
connection is held while the file streams to storage. Same drift as F-04,
F-11, F-13, F-18, F-23, F-27, F-30, F-33 and F-37, in a tenth store.
**Suggested fix:** Fix once for every store, not here: a statement timeout
on the pool in `internal/database`, or one request-scoped
`context.WithTimeout` in shared middleware (the upload route would need its
own longer bound). Current requirement lost: None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 14, target 8d73c59): confirmed by reading, still open; P3 stands. All
four `PgStore` methods (store.go:26, :38, :60, :80) pass the caller's context
to sqlc with no `context.WithTimeout`. None runs in a transaction or takes an
explicit row lock, so a stalled call costs one pool connection and blocks no
other writer. `SaveFile` runs on the request context after the storage
upload, not on the 5-minute upload context.

### F-40 [P3] open - Book file SQL and the real Supabase calls have only a one-off manual run as evidence

**File:** internal/bookfile/store.go:37
**Found:** 2026-11-30 by /audit (scope: current; lens: tests)
**Why it matters:** `store.go` and the real Storage API are outside the unit
tests (fakes for `Store` and `Storage`; `go test -cover` reports 83.2% for
`internal/bookfile` with `store.go` unexercised, and 91.7% for
`internal/supabase` against `httptest` only). The spec says step 7's live
check is their only evidence. It was run once by the builder on 2026-11-30
against a throwaway stack and the owner's real bucket, and is recorded here
because the spec has no evidence section: admin upload 200; list showed the
file; a member's signed link returned 200 with `Content-Type:
application/pdf`, a `Content-Disposition` file name of `Prueba_
archivo_1.pdf`, and bytes identical to the upload (31 bytes); the link
without its token returned 400; a replace kept id 1, set `size_bytes` to
200000, and its link returned the new bytes; the `book_files` row was `1 | 1
| pdf | books/1.pdf | 200000 | 1`; the first link returned 400 after 65
seconds; member upload 403, unknown format 404, unknown book 404, declared
52428801 bytes 413, empty 422, chunked 411, no token 401; the object was
absent before the run and deleted after it (bucket listing `[]`). Not run
live: the 502 path, a file near 50 MB, an upload slower than the server's
15-second read timeout (see F-42), `mobi` and `epub`. A regression in the
SQL or a change in Supabase's API would not be caught by `go test`. Same gap
class as F-10, F-14, F-24, F-26, F-31, F-34 and F-38.
**Suggested fix:** No code change now. Longer term, one opt-in integration
test package would close this class. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 14, target 8d73c59): confirmed, still open; P3 stands.
`go test -count=1 -cover` reproduced 83.2% for `internal/bookfile` and 91.7%
for `internal/supabase`. The independent reviewer did not start Docker, query
a database, or call Supabase, so the live run above is the builder's only and
has no independent repeat. By reading, no defect was found: the generated SQL
matches `queries.sql`; the upsert's conflict target is the table's
`unique (book_id, format)` constraint and it leaves `storage_path` untouched,
which is safe because the path is derived from the same two values;
`pgx.ErrNoRows` maps to `ErrBookNotFound` (store.go:27) and `ErrFileNotFound`
(:81); and the service keeps `size` within 1 to 52,428,800, inside the
`size_bytes > 0` check.

### F-41 [P3] open - Upload checks the format before the admin rule, which the spec order and openapi.yaml do not say

**File:** internal/bookfile/bookfile.go:128
**Found:** 2026-11-30 by /audit (scope: current; lens: quality)
**Why it matters:** The spec's upload order is "identity, path ids, admin
check, length checks, book lookup", and says a member "gets 403 ... before
the body is read". `Service.Upload` validates the format (:128) before
`caller.IsAdmin` (:132), so a member who sends `PUT
/v1/books/12/files/txt` gets 404 "file format not found", not 403
(`TestUploadRefusals`, "unknown format from a member", pins this).
openapi.yaml:825-826 states the 403 rule without the exception. Nothing is
exposed: the three formats are public in the API reference, and no body is
read or storage touched either way. It is a contract ambiguity a client
author could trip on, not a defect.
**Suggested fix:** Owner's choice: move the admin check above the format
check (two lines and one test row), or keep the order and add one sentence
to the upload description in `openapi.yaml`. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 14, target 8d73c59): confirmed, still open; P3 stands. The format
lookup is at bookfile.go:128-131 and the admin check at :132-134;
`TestUploadRefusals` ("unknown format from a member", bookfile_test.go:263)
pins the 404. The handler also answers a malformed book id with 404 before
the service's admin check (handler.go:60-64), so a member sending
`PUT /v1/books/abc/files/epub` gets 404, not 403; the same sentence in
`openapi.yaml` would cover both. No body is read and storage is not touched
on either path.

### F-42 [P3] unverified - The upload's 5-minute deadline extension has never been exercised, and its failure would be silent

**File:** internal/bookfile/handler.go:71
**Found:** 2026-11-30 by /audit (scope: current; lens: tests)
**Why it matters:** The server's `ReadTimeout` is 15 s and `WriteTimeout`
30 s (internal/server/server.go). The upload handler lifts them with
`http.NewResponseController(w).SetReadDeadline/SetWriteDeadline` and
discards both errors (:71-72), which is deliberate so `httptest` recorders
work. By reading, the chain is sound: both middleware writers are
`statusRecorder`, which has `Unwrap` (internal/server/middleware.go:37), so
the controller reaches the real connection. But no test or live run has
sent an upload that takes longer than 15 seconds: the live check used 31
bytes and 200 KB. If the extension ever stopped working (a new middleware
writer without `Unwrap`, for instance), large or slow uploads would be cut
at 15 s with no log line pointing at the cause. Also unknown: whether the
production host's proxy imposes its own request-time or body-size limit
below 5 minutes / 50 MB.
**Suggested fix:** Missing validation: one manual upload of a file near
50 MB over a throttled connection (`curl --limit-rate`) against a local
stack, and the same once against production. Optionally log at warn level
when `SetReadDeadline` returns an error other than
`http.ErrNotSupported`. Current requirement lost: None.
**Resolution:** Re-examined 2026-11-30 by /audit independent (scope: current,
Feature 14, target 8d73c59): still unverified; P3 stands. By reading, the
chain holds: `recoverPanic` and `logRequests` both wrap the writer in
`statusRecorder`, which has `Unwrap` (internal/server/middleware.go:37),
`requestID` passes the writer through, and the handler tests use a bare
`httptest.ResponseRecorder`, so no test runs the handler behind the real
middleware. The reviewer started no server, so no slow upload was sent. Two
related details, also unobserved: the read and write deadlines are the same
instant (handler.go:69-72) and are set before the service starts its own
5-minute upload context (bookfile.go:150), so an upload that uses the whole
window hits the connection deadlines first. The body read then fails, the
service reports `ErrBodyMismatch` (bookfile.go:153), and the `400
invalid_body` answer cannot be written because the write deadline has also
passed, so the client sees a dropped connection, not a timeout message.

### F-43 [P3] unverified - The upload's body counter can be read while the HTTP client is still reading the body

**File:** internal/bookfile/bookfile.go:153
**Found:** 2026-11-30 by /audit independent (scope: current; lens: performance)
**Why it matters:** `Service.Upload` hands a `countingReader` to
`supabase.Client.Upload` and, as soon as that returns, reads its `n`, `eof`,
and `err` fields in `mismatch` (bookfile.go:247) with no synchronization.
`net/http` documents that a `RoundTripper` may keep reading and close the
request body in a separate goroutine after `RoundTrip` returns. That happens
when the answer arrives before the body is fully sent: Supabase refusing
early (a bucket size limit below 50 MB, a rejected key, a missing bucket) or
the 5-minute context expiring mid-upload. `http.NewRequestWithContext` wraps
the reader in a `NopCloser` (supabase.go:54), so the service has no signal
that the transport has finished with it. In those cases the transport's
write goroutine can still be inside `countingReader.Read` (bookfile.go:233)
while the handler goroutine reads the same fields: a data race. The likely
effect is small: the three fields are only compared, never dereferenced, so
the worst outcome is a `400 invalid_body` where `502 storage_unavailable`
was right, or the reverse, and no row is written on either path. The late
read of the request body after the handler returns is tolerated by
`net/http` (it returns an error). Not reproduced: the race detector needs
cgo, which this machine lacks, and the fake `Storage` reads the body
synchronously, so no unit test can show it.
**Suggested fix:** Guard the three fields with a `sync.Mutex` inside
`countingReader` (lock in `Read` around the bookkeeping and in `mismatch`),
about six lines and no new dependency. Then run `go test -race
./internal/bookfile/ ./internal/supabase/` on a Linux runner with a test
whose `httptest` server answers 413 before reading the body. Current
requirement lost: None.
**Resolution:**

### F-45 [P3] open - A few origin forms still pass validation but can never match a browser

**File:** internal/config/config.go:97
**Found:** 2026-12-01 by /audit independent (scope: current; lens: quality)
**Why it matters:** The setting's stated purpose for rejecting entries is
that "an entry in any other form could never match a request", and the server
logs every accepted entry as allowed. `originProblem` still accepts some
entries a browser never sends, because `url.Parse` keeps them unchanged and
the rebuild check at :115 therefore passes:
- a port with leading zeros or out of range (`http://localhost:080`,
  `http://localhost:05173`, `http://localhost:99999`): the port is compared
  only as the strings `80` and `443` (:118), and a browser sends the port as
  a plain number;
- a host with non-ASCII letters (`https://café.example.com`): a browser sends
  the punycode form (`https://xn--caf-dma.example.com`);
- an IPv6 host not in its shortest form (`http://[0:0:0:0:0:0:0:1]:5173`): a
  browser sends `http://[::1]:5173`.

In each case the server starts, logs the entry, and the UI is blocked with no
server-side hint. Nothing is exposed: a wrong entry only ever allows less.
Found by reading `net/url` behaviour; the reviewer could not add a test case
to run it. Low impact: these are unlikely typos, and the fix for the operator
is to correct the entry.
**Suggested fix:** Optional. In `originProblem`, after the rebuild check:
reject a port that is not its own `strconv.Atoi` round trip within 1-65535,
and reject an entry containing a byte above 0x7F ("write the host in its
`xn--` form"). Add one table row for each to `TestLoad`. The IPv6 form can be
left alone. Standard library only. Current requirement lost: None.
**Resolution:**

### F-46 [P3] open - The current-member query and its store mapping have no automated or recorded run

**File:** internal/account/store.go:89
**Found:** 2026-12-01 by /audit independent (scope: current; lens: tests)
**Why it matters:** The spec's Testing section says `/implement` "either runs
the endpoint once against the local database if it is up, or states plainly
that the SQL was verified by reading only". The spec has every step checked
and status `verified`, but records neither. The unit tests run the service
and the route against `fakeStore`, so the fake decides who is active. Not
executed by any test or recorded run: `GetActiveUser` (queries.sql:46), the
`pgx.ErrNoRows` to `ErrNotFound` mapping that turns a removed member into
`401` (store.go:91), and the row-to-`User` mapping (store.go:97-103). The
independent reviewer did not start the server or query the database. By
reading, no defect was found: the query is `GetActiveUserForUpdate` without
`for update`, as the spec requires; the generated SQL
(accountdb/queries.sql.go:74-79) matches `queries.sql` and the generated diff
contains only this query; the lookup is by primary key; and the mapping
copies all five columns the same way `GetActiveUserByEmail` does. Low risk:
the statement is a single-row read that mirrors an existing, used query. Same
gap class as F-10, F-14, F-31 and F-34.
**Suggested fix:** No code change. Call `GET /v1/users/me` once against a
local stack built from this commit: with a member's token (expect `200` and
that member's five fields) and with the token of a member removed afterwards
(expect `401`). Record the result here, then close. Current requirement lost:
None.
**Resolution:**

### F-47 [P3] open - The member-name joins have no automated or recorded run, and the spec's promised note is missing

**File:** internal/attendance/queries.sql:12
**Found:** 2026-12-01 by /audit independent (scope: current; lens: tests)
**Why it matters:** The spec's Testing section says `/implement` "checks each
changed query once against the local database with `explain` if the database
is up ... and otherwise states plainly that the SQL was verified by reading
only". Every step is checked and the status is `verified`, but the spec
records neither. The unit tests run fakes that invent the name
(`memberName` in the proposal and attendance tests, literals in the library
test), so they prove the JSON field and its position, not where the name
comes from. Not executed by any test or recorded run:
- `CreateAttendanceIfAbsent`, rewritten as a `with ... returning` CTE joined
  to `users` (internal/attendance/queries.sql:12-25). `PgStore.Confirm`
  depends on it still returning no row on a conflict (store.go:71);
- `GetAttendance` and `ListAttendancesByMeeting` (queries.sql:27, :44);
- `GetProposalWithVotes` (internal/proposal/queries.sql:18-35), behind
  create, get, vote and unvote;
- `ListLibraryEntries` (internal/library/queries.sql:34);
- the three store mappings (attendance/store.go:167, proposal/store.go:195,
  library/store.go:50).

A smaller gap in the same area: step 3 asks for the name "on every item of
the list", and `TestListRoute` (internal/attendance/handler_test.go:87) lists
one attendance, so it cannot show two items carrying different names. The
library test does this with two entries.

The independent reviewer did not start the server or query the database. By
reading, no defect was found: each join is an inner join on a `not null`
foreign key to `users` (00001_initial_schema.sql:96, :170) and no query
hard-deletes a user, so no row can be dropped; `display_name` is `not null`,
so sqlc generates a plain `string`; the generated SQL matches each
`queries.sql`, and the generated diff is limited to the three expected
packages; the join alias is the proposer or attendee, never the caller or
`confirmed_by`; and a conflict in the CTE yields zero joined rows, which pgx
reports as `pgx.ErrNoRows`, the same signal as before. Low risk: the change
is additive and a wrong join would show as a `500` or a wrong name, not data
loss. Same gap class as F-26, F-34, F-38 and F-46.
**Suggested fix:** No code change required. Against a local stack built from
this commit, confirm a member twice (expect the attendee's name both times
and one XP award), list the meeting's attendances, and read one proposal and
the library; record the result here or in the spec, or record that the SQL
was verified by reading only. Optionally seed a second attendance in
`TestListRoute`. Current requirement lost: None.
**Resolution:** 2026-12-01 (builder, evidence only; status unchanged): before the checkpoint, each of the five changed queries was planned with `explain (costs off)` through psql against the local Compose database, with literal parameters; all five planned without error, no rows were read and nothing was inserted. This shows the statements parse and resolve against the real schema. It does not execute them, and the endpoints have not been called on a running server.

### F-48 [P3] open - The cover column and its store path have no automated run, and goose has not applied migration 3

**File:** internal/book/store.go:64
**Found:** 2026-12-01 by /audit (scope: current; lens: tests)
**Why it matters:** The unit tests run a fake store, so they prove the
rules, the statuses, and the JSON shape, not the database path.
`go test -coverprofile` on `internal/book/` reports 80.1% with every
`store.go` function at 0%. Not executed by any test or recorded run:
- `PgStore.SetCover` (store.go:64): the `pgtype.Text` argument for set and
  for null, and `pgx.ErrNoRows` becoming `ErrNotFound`;
- `toBook` reading a null and a non-null `cover_url` (store.go:79), and the
  same mapping in `internal/library/store.go` (`BookCoverUrl`);
- `internal/database/migrations/00003_book_cover_url.sql` applied by goose
  at startup. Its Up and Down statements were run by hand in `psql` inside
  a rolled-back transaction, with an `explain` of each changed query
  (recorded in the spec's Testing section). That shows the SQL is valid
  against the real schema. It does not show goose parsing the file, and
  `books_cover_url_check` was never exercised with a value;
- the two new routes and `cover_url` on `getBook`, `createBook`, and
  `listLibrary` on a running server.

By reading, no defect was found: the file follows the layout of
`00002_sessions.sql`, the generated SQL matches `queries.sql`, and the
check uses `ilike` so every address the Go rules accept also passes it.
Low risk and additive, but a migration that fails at startup would stop the
server from starting, so this one is worth a real run before deploying.
Same gap class as F-10, F-46 and F-47.
**Suggested fix:** No code change required. Rebuild the local stack so goose
applies migration 3, then as an admin set a cover, read the book and the
library, replace it, and remove it; as a non-admin expect `403`. Record the
result here. Current requirement lost: None.
**Resolution:** Re-examined 2026-12-01 by /audit independent (scope: current,
Feature 19, target b0765fe): confirmed, still open; P3 stands.
`go test -count=1 -cover` reproduced 80.1% for `internal/book` and reported
72.5% for `internal/library`; both `store.go` files are reached only through
fakes. The reviewer did not start Docker, a server, or a database, so the
migration and the SQL have no independent run. By reading, no defect was
found: the migration has the same goose layout as `00002_sessions.sql` and
is picked up by the `migrations/*.sql` embed; adding a nullable column is
compatible with the version already running, whose queries name their
columns; the generated SQL matches both `queries.sql` files and the
generated diff is `bookdb`, `librarydb`, and the shared `Book` model in
each `models.go`; `sqlc.narg` gives a `pgtype.Text` whose zero value is
null (store.go:64-68); and `pgx.ErrNoRows` maps to `ErrNotFound`
(store.go:70). A scratch program outside the project ran the same
`net/url` checks as `validateCoverURL`: every accepted value started with
`https://` in some letter case, so it also passes the `ilike 'https://%'`
check, and both sides count the 2000 limit in characters.

### F-50 [P3] open - The project overview still lists book covers as undecided and has no `cover_url`

**File:** blueprint/context/project-overview.md
**Found:** 2026-12-01 by /audit (scope: current; lens: quality)
**Why it matters:** The overview is the agents' source of truth. Its Open
questions still say who sets a cover, upload or URL, and how it is served
"are not decided", and its `books` data model has no `cover_url`. The owner
decided all three on 2026-12-01 (recorded only in the Feature 19 spec, which
`/complete` archives), and `blueprint/project-plan.md` has no cover data.
A later session reading the overview would see an open decision and a
missing column. `blueprint/reference/schema.sql` is the first migration's
source and is not expected to change.
**Suggested fix:** Add the three decisions and the `books.cover_url` field to
`blueprint/project-plan.md`, then run `/overview`. The plan is user-owned,
so this needs the owner. Current requirement lost: None.
**Resolution:** Re-examined 2026-12-01 by /audit independent (scope: current,
Feature 19, target b0765fe): confirmed, still open; P3 stands.
project-overview.md:213 still lists who sets a cover, upload or URL, and how
it is served as "not decided". The target delta does not touch the overview
or the plan.

### F-51 [P3] open - `cover_url` accepts characters that `format: uri` and a careless UI do not expect

**File:** internal/book/book.go:136
**Found:** 2026-12-01 by /audit independent (scope: current; lens: security)
**Why it matters:** `validateCoverURL` rejects whitespace and control
characters and then relies on `net/url`, which is lenient about the path and
query. A scratch program running the same checks accepted all of these:
- `https://example.com/a"b<c>.png` (a double quote and angle brackets);
- `https://example.com/tapa-ñ.jpg` and `https://exämple.com/c.png`
  (non-ASCII letters, unescaped);
- an address containing U+200B (zero width space) or U+202E (right-to-left
  override), which are format characters, not whitespace or control.

All of them meet the spec's address rules as written, so the code matches
its spec. Two small consequences follow. First, `openapi.yaml` declares
`format: uri` on both `SetBookCoverRequest.cover_url` (:1604) and
`Book.cover_url` (:1628), and a strict URI has none of these characters, so
a client that validates responses against the schema could reject a book the
server returned. Second, the value is stored and returned exactly as sent,
so a UI that builds HTML or CSS by joining strings (against the reference's
"never as HTML" rule) would let a `"` end the attribute. Only an admin can
set a cover and the server never requests the address, so nothing is
reachable on the server side. No test covers any of these inputs.
**Suggested fix:** Owner's choice, not an automatic repair. Either keep the
behavior and make the reference honest (replace `format: uri` with a
sentence saying the address may contain characters a UI must not paste into
HTML or CSS), or tighten `validateCoverURL` to reject `"`, `<`, `>`, `\`,
`^`, `` ` ``, `{`, `|`, `}` and Unicode format characters (`unicode.Cf`),
with one table row each in `TestValidateCoverURL`. Rejecting non-ASCII
letters would refuse addresses that work in a browser today, so leave those
alone unless the owner asks. Standard library only. Current requirement
lost: None.
**Resolution:**

### F-52 [P3] open - The one-comment index and its 409 mapping have never run against a database, and the handoff omits the required note

**File:** internal/comment/store.go:41
**Found:** 2026-12-07 by /audit independent (scope: current; lens: tests)
**Why it matters:** The rule lives in the database. Unit tests run against
the in-memory `fakeStore`, so nothing executes migration 4 or the
`*pgconn.PgError` check (`Code == "23505"` and
`ConstraintName == "comments_one_live_per_member"`). If the constraint name
or code did not match, a second comment would answer `500` instead of `409`
and nothing would fail. By reading, the mapping is correct: Postgres reports
a unique-index violation with the index name as the constraint name, and an
error from the insert inside the CTE reaches `errors.As` through pgx's
wrapping. A read-only query by the reviewer against the local compose
database showed `goose_db_version` at version 3 and no
`comments_one_live_per_member` index, so migration 4 has not been applied
locally. The spec's step 1 Done-when asks for "migration not applied
locally" to be recorded in the review handoff in that case. The pending
request in `review.md` has no such note, and the spec records no manual
second-`POST` run. The same database showed 0 live duplicate
`(book_id, user_id)` pairs, so the migration would succeed there. This is
the same repo-wide gap as F-34 and F-48.
**Suggested fix:** Before or at `/complete`, apply the migration once:
`go run .` against the compose database, or rebuild the API container. Then
confirm `\d comments` lists the index, and send a second `POST` for the same
member and book to see `409 already_commented`. Record what was run, or
record "migration not applied locally" as the spec asks. The long-term fix
is the database test harness proposed in F-34. Current requirement lost:
None.
**Resolution:** 2026-12-07 /audit (scope: current) adds evidence, status
unchanged. During /implement, before this review, the builder ran a build of
the checkpoint code against a throwaway `postgres:17-alpine` container (port
55432, since removed), not the compose database. The server log showed
`migrations applied` versions `[1,2,3,4]`, and `pg_indexes` listed
`CREATE UNIQUE INDEX comments_one_live_per_member ON public.comments USING btree (book_id, user_id) WHERE (deleted_at IS NULL)`.
Over HTTP, the results were: first comment `201`; same member and book
`409 already_commented`; same member, other book `201`; other member, same
book `201`; empty body `422`; delete `204`, then a new comment `201`, then
`409`. Four simultaneous first comments by one member gave one `201` and
three `409`s, leaving one live row. No error-level log lines. The Down
statement dropped the index and the Up statement recreated it. This proves
the 23505 and constraint-name mapping end to end, and also covers F-53's
"different book" case at the database level. Still true: the compose
database is at version 3 (it applies migration 4 on the next
`docker compose up --build`), and the evidence lived only in the builder
chat until now.

### F-53 [P3] open - Two of the one-comment test cases do not test what their names say

**File:** internal/comment/comment_test.go:184
**Found:** 2026-12-07 by /audit independent (scope: current; lens: tests)
**Why it matters:** Step 2's Done-when lists "the same member can comment
on a different book". `TestCreateOnePerBook` does not cover it, and it
cannot as written, because the fake knows only `knownBook`
(comment_test.go:22, :43). In
`TestCreateRouteAlreadyCommented`, the "unknown book wins" case
(handler_test.go:123) posts to book 99, where Ana has no comment. A `404`
there would be the answer even if the check order were reversed, so the case
does not show that `404` wins over `409`. In practice the order cannot go
wrong: a live comment on an unknown book cannot exist (foreign key, and
books are never deleted), and `PgStore.Create` runs `requireBook` first. So
no reachable defect follows. Only the evidence the spec promised is weaker
than the names suggest.
**Suggested fix:** Give the fake a second known book (for example, a set of
book ids) and add one assertion to `TestCreateOnePerBook`: Ana can comment on
the other book while her comment on `knownBook` is live. Rename or drop the
vacuous handler case, or note that the order is guaranteed by the store.
Current requirement lost: None.
**Resolution:**

### F-55 [P3] open - The reviewability query and the store's check order have never run against a database

**File:** internal/comment/store.go:36
**Found:** 2026-12-09 by /audit (scope: current; lens: tests)
**Why it matters:** The rule lives entirely in SQL and in `PgStore`:
`GetBookReviewability` (internal/rating/queries.sql:4,
internal/comment/queries.sql:4) decides reviewability, and `PgStore.Rate`
(internal/rating/store.go:25) and `PgStore.Create` (internal/comment/store.go:36)
order the checks (404, then `book_not_read`, then the insert whose unique
violation becomes `already_commented`). The unit tests use fake stores that
hard-code book 4 as not reviewable, so they prove the service passes the
error through and the handlers map it to 409, but not that the query reads
the enum and the status filter correctly, nor that `book_not_read` really
wins over `already_commented`. `TestCreateRouteBookNotRead`'s "wins over
already commented" and `TestCreateBookNotRead`'s matching assertion test the
fake's own ordering, the same pattern as F-53. The spec's Testing section
states the SQL is not covered, and no manual run is recorded. Same class as
F-34 and F-38.
**Suggested fix:** Before `/complete`, run the spec's Try-it-now path against
`docker compose up --build` (catalog-only or proposed book -> 409; after an
admin starts a reading of it -> 200 on rating and 201 on comment) and record
it in the spec. In the tests, either rename the precedence cases to say they
check the handler's mapping, or add a comment that the order is guaranteed by
`PgStore`. Current requirement lost: None.
**Resolution:**

### F-56 [P3] open - Migration 00006 has never been applied by goose, though step 2's done-when says the server started with it

**File:** internal/database/migrations/00006_attendance_per_proposal.sql:8
**Found:** 2026-12-10 by /audit independent (scope: current; lens: tests)
**Why it matters:** Step 2 is checked and the spec is `verified`, but its
done-when ("with `docker compose up -d db` and `go run .`, the server logs the
migration as applied and starts", current-feature.md:99) has no recorded run,
and the spec's own Testing section says "nobody has run that yet"
(current-feature.md:233). The local Compose database still reports
`goose_db_version` 5, with `attendances.meeting_id` and the `meetings` table
present, so goose has not applied 00006 there. The migration runs at startup
before the server listens, so a failure would stop the server. Independent
partial evidence, inside one `begin ... rollback` on that database (state
confirmed unchanged afterwards): the Up statements applied cleanly and
produced the table `schema.sql` describes (`proposal_id` not null, FK to
`proposals`, unique `attendances_one_per_member`, `attendances_user_id_idx`
kept, `meetings` gone); the Down statements then restored `meeting_id`, the
`attendances_meeting_id_user_id_key` constraint and `meetings` with its
index. Not observed: goose's own run and version bookkeeping, and the server
starting on the migrated schema.
**Suggested fix:** No code change. Before `/complete`, run the done-when as
written (`docker compose up -d db`, then `go run .` with the env vars from
AGENTS.md), record in the spec that the log shows version 6 applied and the
server listening, then close. Current requirement lost: None.
**Resolution:**

### F-57 [P3] open - The spec says Confirm checks the picked status before the member, but the code checks the member first

**File:** internal/attendance/store.go:42
**Found:** 2026-12-10 by /audit independent (scope: current; lens: quality)
**Why it matters:** Build step 2 says "Confirm: after the lock, a
`reading_proposal` status returns `ErrProposalNotPicked`; then the existing
active-member check, insert, and XP award run unchanged"
(current-feature.md:76-78). The code runs `ActiveUserExists` (store.go:42)
and only then the status check (store.go:51), with a comment pointing at
"Order of checks" in `openapi.yaml` (existence `404` before state `409`).
`TestRoutesErrors` asserts the built order ("confirm: unknown member on
unpicked proposal" -> 404, handler_test.go:130). The built order agrees with
the project-wide API contract and with the spec's own "then not-found /
conflict" clause, so the behavior is the better choice; the spec bullet is
what is wrong. The verified spec is archived as the record of this feature,
and it contradicts the shipped behavior.
**Suggested fix:** Correct the step 2 bullet to say the active-member check
runs first and a `reading_proposal` status then returns
`ErrProposalNotPicked`, matching "Order of checks". No code change. Current
requirement lost: None.
**Resolution:**

### F-58 [P3] open - The spec's "no token: 401" handler test for the attendance routes was not added

**File:** internal/attendance/handler_test.go:173
**Found:** 2026-12-10 by /audit independent (scope: current; lens: tests)
**Why it matters:** The Testing section lists "no token: `401`" among the
`handler_test.go` cases on the new paths (current-feature.md:225). No
attendance test sends a request without a token: `newTestMux` always
replaces `account.RequireAuth` with `withCaller` or `passThrough`, and
`TestRoutesWithoutIdentity` asserts `500` for a broken middleware, not `401`.
The behavior itself is very likely correct: all three routes are wrapped in
`h.requireAuth` (handler.go:29-31) and `main.go` passes
`accounts.RequireAuth`, which `TestRequireAuth` (internal/account/handler_test.go:15)
covers. The gap is a listed test that does not exist while the step is
checked off.
**Suggested fix:** Either add a small test that registers the handler with
a stand-in middleware answering `401` and asserts no store call, or drop the
item from the spec's Testing list with a note that `401` is covered by
`account.RequireAuth`'s tests. Current requirement lost: None.
**Resolution:**

### F-59 [P3] open - xp.go still describes the attendance award as attendance at a meeting

**File:** internal/xp/xp.go:27
**Found:** 2026-12-10 by /audit independent (scope: current; lens: quality)
**Why it matters:** The doc comment on `RuleAttendanceConfirmed` reads
"the rule_key of the award for a confirmed attendance at a meeting".
Meetings no longer exist after this feature; attendance is per picked
proposal. It is the only remaining mention of meetings in Go code outside
the migration and the old-path test, and the spec's goal is that meetings
are removed. Doc-only; no behavior is affected.
**Suggested fix:** Change it to "a confirmed attendance of a picked
proposal" (or "of a book the club read"). Current requirement lost: None.
**Resolution:**

### F-60 [P3] open - The attendance fake store matches attendances by member only, ignoring the proposal

**File:** internal/attendance/attendance_test.go:52
**Found:** 2026-12-10 by /audit (scope: current; lens: tests)
**Why it matters:** The real store keys an attendance on `(proposal_id, user_id)`.
The fake's `Confirm` treats a member as already confirmed if they have an
attendance on any proposal, and its `Unconfirm` deletes the member's first
attendance whatever `proposalID` was given. `TestListAnyMemberAndUnpicked`
already calls `Unconfirm(unpickedProposal, 7)` after confirming member 7 on
proposal 4: the fake silently deletes the proposal-4 attendance, and the test
passes only because it asserts nothing afterwards. The fake cannot catch a
service or handler regression in per-proposal behavior, and no test covers a
member attending two picked proposals.
**Suggested fix:** Match on `a.ProposalID == proposalID && a.UserID == userID`
in the fake's `Confirm` and `Unconfirm`. Make a second proposal picked in the
fake, and add a case that confirms one member on both and un-confirms one,
asserting the other remains. Current requirement lost: None.
**Resolution:**

### F-61 [P3] open - schema.md's XP example shows 20 points for an attendance; the code awards 10

**File:** blueprint/reference/schema.md:209
**Found:** 2026-12-10 by /audit (scope: current; lens: quality)
**Why it matters:** The XP ledger example rows show `+20` / `-20` for
`attendance_confirmed`, but `xp.AttendanceConfirmedPoints` is `10`
(internal/xp/xp.go:38), which `openapi.yaml` also documents. The drift is
older than this feature, but feature 24 edited this file's attendance rules
and left the example inconsistent with them.
**Suggested fix:** Change the example to `+10` / `-10`. Current requirement
lost: None.
**Resolution:**

### F-62 [P3] open - Migration 00007 and the moved start/finish store paths have never run through goose or HTTP, though step 3 is checked

**File:** internal/database/migrations/00007_fold_readings_into_proposals.sql:7
**Found:** 2026-12-10 by /audit independent (scope: current; lens: tests)
**Why it matters:** Step 3's done-when asks for `docker compose up --build`,
the migration applying at startup, and curl calls for start (by
`proposal_id` and by `book_id`), get, finish, finish again, and the library
(current-feature.md:111-129). The step is checked and the spec is
`verified`, but its own Result says the HTTP calls "were **not** run". The
local Compose database still reports `goose_db_version` 5 with
`club_readings` present, so goose has applied neither 00006 (F-56) nor 00007.
The migration runs before the server listens, so a failure stops startup.
The Go side of `PgStore.StartFromProposal`, `StartFromBook` and `Finish`
(internal/proposal/reading_store.go:25, :54, :129), and the new picked-field
scans in `toProposal` and the library's `toEntry`, have no automated test
(the unit tests use fakes) and no recorded HTTP run. Independent partial
evidence from this review, inside one `begin ... rollback` on that database
(state confirmed unchanged afterwards: version 5, `club_readings` present):
00006 Up and 00007 Up applied, the three existing readings' pickers and
dates were copied onto proposals 5, 6 and 7, `proposals_id_book_id_key` was
dropped; `PickProposal`, `CreatePickedProposal`, `FinishProposal` (null
`ends_on` keeps the date) and the library select returned the expected rows;
a second pick and a direct add during a reading failed on
`proposals_one_currently_reading`; both new checks rejected bad rows; 00007
Down restored `club_readings` (5 rows) and the unique constraint, and Up ran
again. `sqlc diff` reports the generated code matches the queries. By
inspection no defect was found. Not observed: goose's own run and version
bookkeeping, the server starting on the migrated schema, and any request
through the real store.
**Suggested fix:** No code change. Before `/complete`, run step 3's live part
as written (or the Try-it-now path), record the statuses and shapes in the
spec, then close this together with F-56. Or uncheck the live part of step 3
as the step itself instructs when it cannot run. Current requirement lost:
None.
**Resolution:** Re-examined 2026-12-10 by /audit (scope: current; all lenses): still open. Working tree code still equals `c4608d7`; local database still at goose version 5; no server run or HTTP request recorded since.
