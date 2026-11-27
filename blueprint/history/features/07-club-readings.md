# Feature: Club readings

**From build-plan:** feature 7
**Build attempt:** 1
**Branch:** feature/club-readings
**Status:** verified

## Goal

Admins start the club reading a book and later mark it as read. A reading
starts either by picking an open proposal or by adding a catalog book directly.
The proposal's `status` moves `reading_proposal` -> `currently_reading` ->
`already_read`, and each reading has one `club_readings` row with optional
dates. Only one book is read at a time.

Decisions taken during `/feature` (user-confirmed 2026-11-27):

- **Direct add on a book with an open proposal:** the existing open proposal is
  picked. It keeps its proposer, pitch, and votes. No second proposal row is
  created for that book.
- **Direct add with no open proposal:** a proposal row is created with the
  admin as `proposed_by`, already `currently_reading`, with no pitch. It earns
  no XP and records no vote (`vote_count` 0).
- **Dates:** the admin supplies them. `starts_on` and `ends_on` are optional
  when a reading starts, and `ends_on` is optional when it is marked as read.
  Anything not sent stays null. There is no separate edit endpoint.

Decisions taken while writing this spec (reversible, recorded for review):

- **Resource and routes:** a `Reading` resource under `/v1/readings`:
  `POST /v1/readings` (start), `GET /v1/readings/{id}`, and
  `PUT /v1/readings/{id}/finished` (mark as read), following the
  `PUT /v1/users/{id}/admin` and `PUT /v1/proposals/{id}/vote` pattern.
- **One start endpoint, two sources:** the `POST` body carries exactly one of
  `proposal_id` (pick) or `book_id` (add directly).
- **Retries:** starting the reading that is already the current one returns
  `200` with the existing reading instead of `201`, like the `201`/`200` rule
  of `POST /v1/books/{id}/proposals`. Finishing a finished reading returns the
  same `200` body. In both cases the stored dates are not changed.
- **Ids named in the body:** a well-formed id with no row gives `404`
  `not_found`, the same code the path-id endpoints use. A malformed id gives
  `422` `validation_failed`.
- **Admin check:** the service checks `account.Identity.IsAdmin` (the fast
  check `ListMembers` uses). It is not re-read under a lock: a reading started
  by an admin who is demoted during the same request is acceptable here.
- **Package:** a new `internal/reading` package with its own `queries.sql` and
  sqlc output, like `internal/proposal`. Its queries read and update
  `proposals` and `club_readings`.

## In scope

- `POST /v1/readings`: admins only. JSON body:
  `{proposal_id?, book_id?, starts_on?, ends_on?}`.
  - A member who is not an admin gets `403` `forbidden` `admin access
    required`. This check comes before body validation results are returned.
  - Exactly one of `proposal_id` and `book_id` is required. Both, neither, or
    an id that is not a positive int64 written as a string gives `422`
    `validation_failed`.
  - `starts_on` and `ends_on` are optional `YYYY-MM-DD` strings (or null). A
    malformed date gives `422`. `ends_on` before `starts_on` gives `422`.
  - With `proposal_id`:
    - no such proposal: `404` `proposal not found`
    - proposal is `already_read`: `409` `proposal_not_open`
    - proposal is the current reading: `200` with its existing reading
    - another reading is in progress: `409` `reading_in_progress`
    - otherwise: the proposal becomes `currently_reading` and its reading is
      inserted in the same transaction. `201` with the Reading.
  - With `book_id`:
    - no such book: `404` `book not found`
    - the book is the current reading: `200` with the existing reading
    - another reading is in progress: `409` `reading_in_progress`
    - the book has an open proposal: that proposal is picked, as above. `201`.
    - otherwise: a `currently_reading` proposal (admin as proposer, no pitch,
      no XP, no vote) and its reading are inserted together. `201`.
  - Other open proposals are not touched. They keep collecting votes.
- `PUT /v1/readings/{id}/finished`: admins only. JSON body `{ends_on?}`
  (`{}` is valid).
  - Not an admin: `403`. `{id}` not a positive int64, or no such reading:
    `404` `reading not found`.
  - Reading is `currently_reading`: its proposal becomes `already_read`. If
    `ends_on` was sent it is stored; otherwise the stored `ends_on` is kept.
    `200` with the Reading.
  - A sent `ends_on` before the reading's `starts_on` gives `422`, and nothing
    changes.
  - Reading is already `already_read`: `200` with the Reading, unchanged (a
    sent `ends_on` is ignored).
- `GET /v1/readings/{id}`: any authenticated member. `200` with the Reading, or
  `404` `reading not found`.
- `internal/proposal` (changed): the duplicate-proposal path in
  `PgStore.FindOrCreate` no longer returns `500` when the open proposal was
  picked between its two statements. It retries the insert a bounded number of
  times. The "revisit in Feature 7" comment is replaced.
- `openapi.yaml`: the three operations, the `Reading` schema, and the
  `proposal_not_open` and `reading_in_progress` conflict responses.
- Wiring in `main.go`, and the new package in `sqlc.yaml`.

## Out of scope

- Listing readings or books by status, including "what is the club reading
  now" (Feature 8, Library).
- Meetings and attendance (Features 9 and 10).
- Editing a reading's dates after the fact, undoing a pick, or reopening a
  finished reading. The status lifecycle only moves forward.
- XP for picking, finishing, or adding directly. The only XP rules are
  `proposal_created` and `attendance_confirmed`.
- Closing or changing other open proposals when a book is picked.
- Stopping a member from proposing a book that is currently being read. That
  is existing behavior of `POST /v1/books/{id}/proposals`.
- Creating a catalog book inside `POST /v1/readings`. The admin adds it first
  with `POST /v1/books`.
- Any schema migration. `club_readings`, the status enum, and the
  one-`currently_reading` index already exist in `00001_initial_schema.sql`.

## Build loop

`workflow.stepReview` is `feature`. Build all steps, then stop once for review
before `/check`. `workflow.checkpointCommits` is `disabled`, so do not commit
between steps. `/complete` creates the single feature commit on
`feature/club-readings`.

After each step, run `gofmt -l .` (expect no output), `go vet ./...`, and
`go test ./...`. A step is done only when all three pass.

## Build steps

- [x] **1. Pick a proposal, and read a reading**
  - Create `internal/reading` with `reading.go` (the `Reading` type, errors,
    `Store` interface, `Service`), `store.go` (`PgStore`), `handler.go`,
    `queries.sql`, and generated `readingdb`. Add the package to `sqlc.yaml`
    following the existing entries, and regenerate with the documented sqlc
    command.
  - `Reading`: `ID`, `ProposalID`, `BookID`, `Status` (its proposal's status),
    `StartsOn` and `EndsOn` (nil when unset), `CreatedBy`, `CreatedAt`.
  - Errors: `ErrNotFound` (`reading not found`), `ErrProposalNotFound`
    (`proposal not found`), `ErrProposalNotOpen`, `ErrReadingInProgress`,
    `ErrForbidden` (`admin access required`), and a `*ValidationError` like
    the proposal package's.
  - Service `Start`: refuse non-admins first, then validate the body fields
    (exactly one source, id format, date format, date order through one shared
    date-range helper), then call the store. In this step only `proposal_id`
    reaches the store; `book_id` is added in step 2.
  - Store `StartFromProposal`, one transaction: lock the proposal row
    (`for update`), branch on its status as listed in In scope, update the
    status, and insert the `club_readings` row with the admin as `created_by`.
    Map a unique violation on `proposals_one_currently_reading` to
    `ErrReadingInProgress`. Confirm that constraint name against the
    migration before relying on it.
  - Store `Get`: one query joining `club_readings` to its proposal for the
    status.
  - Handler: `POST /v1/readings` and `GET /v1/readings/{id}` behind
    `requireAuth`, using `api.DecodeJSON`, `api.WriteJSON`, and
    `api.WriteError`. Ids are JSON strings, dates are `YYYY-MM-DD` or null,
    and `created_at` is RFC 3339 UTC.
  - Wire the handler in `main.go` and document both operations in
    `openapi.yaml`.
  - Tests (fake store): the service refuses non-admins without calling the
    store, rejects both/neither source, malformed ids, malformed dates, and
    `ends_on` before `starts_on`. Handler tests cover `201`, `200` (existing
    reading), `403`, `404`, `409` for both conflict codes, `422`, invalid
    JSON, and the `GET` `200`/`404` cases, including null dates in the body.
  - **Done when:** the tests above pass, `go build ./...` succeeds with the
    regenerated sqlc code committed alongside, and gofmt and vet are clean.

- [x] **2. Add a book directly**
  - Store `StartFromBook`, one transaction, in this order: check the book
    exists (`ErrBookNotFound`); read the current reading, returning it when it
    is this book and `ErrReadingInProgress` when it is another; lock the
    book's open proposal if there is one and pick it; otherwise insert a
    `currently_reading` proposal (admin as `proposed_by`, null pitch) and its
    reading. It writes no `xp_events` row and no `votes` row.
  - Map the same unique violation to `ErrReadingInProgress` for the race where
    another reading starts between the check and the write.
  - Service `Start` routes `book_id` to `StartFromBook`. Update `openapi.yaml`
    for the second source.
  - Tests: the service routes each source to the right store method, and the
    handler returns `404` `book not found`, `201`, and `200` for the `book_id`
    path.
  - **Done when:** those tests pass and gofmt, vet, and the full test run are
    clean.

- [x] **3. Mark a reading as read**
  - Store `Finish`, one transaction: read the reading with its proposal locked
    (`for update` on the proposal row). Unknown id gives `ErrNotFound`. An
    `already_read` reading is returned unchanged. Otherwise check a sent
    `ends_on` against the stored `starts_on` with the shared date-range
    helper, store `ends_on` when sent, and set the proposal to `already_read`.
  - Service `Finish` refuses non-admins and validates the `ends_on` format
    before calling the store.
  - Handler: `PUT /v1/readings/{id}/finished` with a JSON body (`{}` valid).
    Document it in `openapi.yaml`.
  - Tests: the date-range helper (nil combinations, equal dates, end before
    start), the service's admin and format checks, and handler cases for
    `200`, `403`, `404`, `422`, and the repeated `PUT` returning the same
    body.
  - **Done when:** those tests pass and gofmt, vet, and the full test run are
    clean.

- [x] **4. Duplicate proposals survive a concurrent pick**
  - In `internal/proposal/store.go` `FindOrCreate`, when the lookup after an
    insert conflict finds no open proposal, run the insert again instead of
    returning an error. Bound the loop (three attempts), and return an error
    only if it still cannot resolve. Replace the "revisit in Feature 7"
    comment with what the code now does.
  - No behavior changes for callers: the result is still `201` created or
    `200` existing.
  - **Done when:** the existing proposal tests still pass, and gofmt, vet, and
    the full test run are clean. State in the Notes that the retry path has no
    automated or live evidence, because it needs a concurrent pick.

- [x] **5. Live check against Postgres**
  - With Docker Desktop running, start `docker compose up --build`. Use an
    admin account (the first-admin SQL in `AGENTS.md`) and a member account.
    1. Member `POST /v1/readings`: `403`.
    2. Member proposes book A. Admin picks it by `proposal_id` with a
       `starts_on`: `201`, status `currently_reading`. `GET /v1/proposals/{id}`
       shows `currently_reading`, and a vote on it gives `409` `voting_closed`.
    3. Repeat the same `POST`: `200`, same reading, dates unchanged.
    4. Admin starts book B by `book_id`: `409` `reading_in_progress`.
    5. Admin finishes reading A with an `ends_on` before `starts_on`: `422`.
       With a valid `ends_on`: `200`, status `already_read`. Repeat: same body.
    6. Admin starts book B by `book_id` (no open proposal): `201`. In psql the
       new proposal has the admin as `proposed_by`, and `xp_events` and `votes`
       gained no rows for it.
    7. Finish B. A member proposes book C, then the admin starts C by
       `book_id`: `201`, and the reading's `proposal_id` is the member's
       proposal, with its votes kept.
    8. `GET /v1/readings/{id}` as the member returns each reading, and an
       unknown id returns `404`.
  - Record the commands and observed results in this spec's Notes. This is the
    only evidence for the SQL (row locks, the unique-violation mapping, and
    the two-table transactions). If Docker is unavailable, say so, and do not
    claim the SQL was verified.
  - **Done when:** each check above was observed against a real Postgres (or
    its absence is recorded), and `gofmt -l .`, `go vet ./...`, and
    `go test ./...` all pass.

## Files / areas

- `internal/reading/` (new): `reading.go`, `store.go`, `handler.go`,
  `queries.sql`, `readingdb/*` (sqlc output only), `reading_test.go`,
  `handler_test.go`.
- `sqlc.yaml`: the new package entry.
- `main.go`: construct and register the reading handler.
- `internal/proposal/store.go`: the `FindOrCreate` retry.
- `openapi.yaml`.
- Not touched: migrations, `internal/xp`, `internal/account`, and the proposal
  handler and service.

## Data / contracts

- **Tables** (existing): `club_readings` (`proposal_id` unique, composite FK
  `(proposal_id, book_id)` to `proposals`, nullable `starts_on`/`ends_on` with
  `ends_on >= starts_on`, `created_by`, `created_at` by DB default) and
  `proposals.status`. The partial unique index
  `proposals_one_currently_reading` allows one `currently_reading` proposal.
- **Reading JSON** (all Reading responses):
  `{id, proposal_id, book_id, status, starts_on, ends_on, created_by, created_at}`.
  Ids are strings. `status` is `currently_reading` or `already_read`.
  `starts_on` and `ends_on` are `YYYY-MM-DD` strings or `null`, always present.
  `created_at` is RFC 3339 UTC.
- **Routes and results:**
  - `POST /v1/readings`: `201` or `200` Reading; `400` invalid JSON; `401`;
    `403` `forbidden`; `404` `not_found`; `409` `proposal_not_open` or
    `reading_in_progress`; `422` `validation_failed`; `500` `internal`.
  - `PUT /v1/readings/{id}/finished`: `200` Reading; `400`; `401`; `403`;
    `404`; `422`; `500`.
  - `GET /v1/readings/{id}`: `200` Reading; `401`; `404`; `500`.
  - Errors use the existing `{"error":{"code","message"}}` shape. Match the
    existing invalid-JSON status and code from `api.WriteInvalidJSON`.
- **Actor:** `created_by` and a direct add's `proposed_by` are always the
  session's `account.Identity.UserID`. There is no client-supplied user id.
- **Authorization:** start and finish need `Identity.IsAdmin`, checked in the
  service. `GET` needs only a valid session.
- **Atomicity:** the status change and the `club_readings` insert commit
  together, as do a direct add's proposal and reading, and a finish's status
  change and `ends_on`.
- **Concurrency:** the proposal row is locked `for update` before its status
  changes, which waits for in-flight votes (`for share`). Two admins starting
  different readings at once end with one `201` and one `409`
  `reading_in_progress`, enforced by the unique index. Two identical direct
  adds racing may also give one `201` and one `409` instead of `200`.
- **Idempotency:** a repeated start of the current reading returns `200`, and
  a repeated finish returns the same `200` body.

## Testing

- `go test ./...`, the repository's only test command. Unit tests use a
  hand-written fake store and `httptest`, like `internal/proposal`. There is
  no database in unit tests.
- Baseline on `master` at `8f52608` (2026-11-27): `go build ./...` and
  `go test ./...` pass.
- SQL behavior is not covered by unit tests. Step 5's live check is its
  evidence and must be reported as run or not run. Step 4's retry path has no
  evidence beyond reading the code.
- No browser tests (no UI and no Browser tests command).

## Notes for the AI

- Follow the proposal package's patterns: `pathID`, `writeNotFound`,
  `internalError`, the identity check, a `writeServiceError` switch, and
  `defer tx.Rollback(ctx)` right after begin.
- Keep driver errors in the store. The service and handler see only the
  package's named errors and `*ValidationError`.
- The service takes the caller's `account.Identity` for start and finish, so
  the admin rule is testable without HTTP.
- Parse dates strictly with `time.DateOnly`. Never derive a date from the
  server clock.
- A failed unique-violation statement aborts its transaction. Return right
  after mapping it; do not run further statements in that transaction.
- Do not add a status column, a migration, or an XP rule. Do not call
  `xp.Award` or insert votes anywhere in `internal/reading`.
- Use explicit column lists, and keep each transaction to the statements
  listed in the step.

### Build evidence (2026-11-27)

- sqlc 1.29.0 generated `internal/reading/readingdb` from the new
  `queries.sql` (cached image, run with `--network none`). `date` columns map
  to `pgtype.Date`. The index name `proposals_one_currently_reading` was
  confirmed in `00001_initial_schema.sql:110`.
- Final gate: `gofmt -l .` printed nothing, and `go vet ./...`,
  `go build ./...`, and `go test -count=1 ./...` all passed.
- Clarifications against the spec text, both documented in `openapi.yaml`:
  - An id sent as a JSON number (not a string) is rejected by strict decoding
    with `400` `invalid_json`. Only a string that is not a positive integer
    gives `422`.
  - JSON decoding runs in the handler before the service's admin check, so a
    non-admin who sends malformed JSON gets `400`, not `403`. A non-admin with
    a well-formed body always gets `403`, before any field validation.
- Live check: with user approval, the api container was rebuilt with
  `docker compose up -d --build api` against the running local Postgres 17,
  and the scratchpad script `smoke-readings.sh` ran with throwaway
  `smoke-*@example.test` accounts (one promoted to admin in psql). Observed:
  1. A member's `POST /v1/readings` returned `403` `forbidden`.
  2. The admin picked the member's proposal with `starts_on`: `201`,
     `currently_reading`. `GET /v1/proposals/{id}` showed `currently_reading`,
     and a vote on it returned `409` `voting_closed`.
  3. Repeating the pick with a different `starts_on`, and starting the same
     book by `book_id`, both returned `200` with the same reading and the
     original dates.
  4. Starting another book by `book_id`, and picking another open proposal,
     both returned `409` `reading_in_progress` (the second through the unique
     index). Unknown proposal and book ids returned `404`.
  5. Finishing with `ends_on` before `starts_on` returned `422` and changed
     nothing. A member's finish returned `403`. A valid finish returned `200`
     `already_read` with the new `ends_on`, and a repeat with another date
     returned the identical body. Picking the read proposal returned `409`
     `proposal_not_open`.
  6. A direct add with no open proposal returned `201`. Its proposal row has
     the admin as `proposed_by`, status `currently_reading`, and a null pitch.
     `xp_events` (4) and `votes` (6) did not change.
  7. After finishing with `{}` (dates kept), a direct add of a book with a
     member's open proposal returned `201` with that proposal's id, and the
     proposal kept its 1 vote.
  8. `GET /v1/readings/{id}` as the member returned all three readings, and
     an unknown or non-numeric id returned `404`.
  The script finished its last reading, so no proposal is left
  `currently_reading`. The throwaway rows remain in the local database.
- Not exercised: concurrent requests. The `for update` locks, the race between
  two starts, and step 4's `FindOrCreate` retry (which needs a pick to land
  between its two statements) rest on reading the code and on Postgres
  row-lock semantics. The retry path has no automated or live evidence.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":20365,"specSha256":"f0173e0db446c1f69e331b58d38af2723e4d5e39941595c6505f3b3657c7c867","branch":"refs/heads/feature/club-readings","head":"7c437c13275b2418fac8e784b7f7c6264cbaec17","baseRef":"refs/heads/master","baseCommit":"8f52608036c131f256b6f9c127ab392c064bdf8f","sourceTree":"88fcf0a87c30de5fb33f713e874b2165d9bca291","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 7c437c13275b2418fac8e784b7f7c6264cbaec17
**Base commit:** 8f52608036c131f256b6f9c127ab392c064bdf8f
**Base ref:** master
**Spec hash:** f0173e0db446c1f69e331b58d38af2723e4d5e39941595c6505f3b3657c7c867
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-11-27T12:22:19Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-27T12:25:07Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`, `git merge-base master HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain --untracked-files=all`: pass (target, base, and spec hash match; only `blueprint/context/review.md` differed before this review)
- `go build ./...`: pass
- `go vet ./...`: pass
- `gofmt -l .`: pass (no output)
- `go test -count=1 ./...`: pass
- `docker run --rm --network none -v <repo>:/src:ro -w /src sqlc/sqlc:1.29.0 diff`: pass (generated `readingdb` matches `queries.sql`; no diff)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)
- Live HTTP or SQL check against Postgres: unavailable (the reviewer does not start or write to the Compose stack or its database)

### Evidence

- Whole `8f52608..7c437c1` delta read: `internal/reading/` (`reading.go`, `store.go`, `handler.go`, `queries.sql`, both test files, generated `readingdb`), `internal/proposal/store.go`, `main.go`, `sqlc.yaml`, `openapi.yaml`, and the spec. Also read for reachability: `internal/proposal/queries.sql`, `internal/api`, `internal/account` identity loading, and `00001_initial_schema.sql:90-150`.
- Authorization: `Service.Start` and `Service.Finish` check `Identity.IsAdmin` before any validation or store call (reading.go:97, :141); the identity comes from the session lookup, and `created_by` / `proposed_by` only from `Identity.UserID`. `GET` needs only a session, as specified.
- Transactions: every unique-violation path (`pick` store.go:124, `StartFromBook` :109) returns without another statement in the aborted transaction; `defer tx.Rollback` follows each `Begin`; commit is the last step of each write path.
- Locking: each reading transaction locks at most one proposal row (`FOR UPDATE`) before writing, and vote and `FindOrCreate` transactions hold only `FOR SHARE` on one row, so no lock cycle was found. A pick that waits behind a vote, and a `FindOrCreate` lookup that waits behind a pick and then re-evaluates to no rows, both resolve; the bounded retry then inserts.
- Constraint name `proposals_one_currently_reading` confirmed at `00001_initial_schema.sql:110`.
- `openapi.yaml` operations, status codes, request schemas and the `Reading` schema match the handlers, apart from F-20.
- Unit and `httptest` cases cover every test item listed in the spec's build steps; no skipped, focused, or placeholder tests.

### Findings

- F-18 [P3] open - Reading store database calls run without a deadline
- F-19 [P3] open - Reading store's lock and race paths have no automated or independent evidence
- F-20 [P3] open - openapi.yaml does not state that invalid JSON is answered before the admin check
- F-13 [P3] open - re-examined, still open (line references updated)
- No P0, P1, or P2 findings.

### Remaining risk

- `go test -race ./...` unavailable: no cgo or C compiler on this machine.
- Live check against Postgres unavailable to the reviewer: the SQL, row locks, unique-violation mapping and two-table transactions rest on the builder's recorded sequential live check and on code reading.
- No concurrent request was run by anyone. The start/start, start/vote and start/finish races and the `FindOrCreate` retry are judged correct by reading the code and Postgres READ COMMITTED semantics only (F-19).
- All reading store calls run without a deadline while holding row locks (F-18).

## Try it now

Run or do (Docker Desktop running and `.env` copied from `.env.example`; you rebuild and start the stack):

```
docker compose up --build
```

Then, in Git Bash:

```bash
signup() { curl -s -X POST localhost:8080/v1/users -H 'Content-Type: application/json' \
  -d "{\"email\":\"$1\",\"password\":\"try-password-123\",\"display_name\":\"$2\"}" | sed 's/.*"token":"\([^"]*\)".*/\1/'; }
A=$(signup read-admin@example.com Read-Admin)
docker compose exec -T db psql -U mate -d mate_literario -c \
  "update users set is_admin = true where email = 'read-admin@example.com';"
BOOK=$(curl -s -X POST localhost:8080/v1/books -H "Authorization: Bearer $A" -H 'Content-Type: application/json' \
  -d '{"title":"Ficciones","author":"Jorge Luis Borges"}' | sed 's/.*"id":"\([0-9]*\)".*/\1/')
R=$(curl -s -X POST localhost:8080/v1/readings -H "Authorization: Bearer $A" -H 'Content-Type: application/json' \
  -d "{\"book_id\":\"$BOOK\",\"starts_on\":\"2026-12-01\"}")
echo "$R" | sed 's/.*\("status":"[a-z_]*","starts_on":"[0-9-]*"\).*/\1/'
ID=$(echo "$R" | sed 's/.*"id":"\([0-9]*\)".*/\1/')
curl -s -X PUT localhost:8080/v1/readings/$ID/finished -H "Authorization: Bearer $A" -H 'Content-Type: application/json' \
  -d '{"ends_on":"2026-12-20"}' | sed 's/.*\("status":"[a-z_]*","starts_on":"[0-9-]*","ends_on":"[0-9-]*"\).*/\1/'; echo
```

Expected:

```
UPDATE 1
"status":"currently_reading","starts_on":"2026-12-01"
"status":"already_read","starts_on":"2026-12-01","ends_on":"2026-12-20"
```

(If this email or book already exists from an earlier run, change them. If another reading is in progress, finish it first.)

This proves:

An admin can start reading a catalog book directly and then mark it as read,
with the dates they supplied stored on the reading.
