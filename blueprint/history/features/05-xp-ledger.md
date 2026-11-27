# Feature: XP ledger

**From build-plan:** feature 5
**Build attempt:** 1
**Branch:** feature/xp-ledger
**Status:** verified

## Goal

Members earn XP automatically for proposing a book. When a proposal is
created, the proposer gets one award in the append-only `xp_events` ledger, in
the same transaction as the proposal. A proposal never pays out twice. This
feature also adds the small ledger package that later XP rules reuse:
attendance awards and reversals in Feature 10, and totals and levels in
Feature 11.

Decisions taken during `/feature` (user-confirmed 2026-11-26):

- **Points:** creating a proposal earns **2 XP** (`rule_key`
  `proposal_created`). This answers the "points per rule" half of the
  overview's open question "XP numbers". The level formula stays with
  Feature 11. Each event row stores its own `points`, so changing the
  constant later affects only new awards.
- **No backfill:** only proposals created after this feature lands earn XP.
  Nothing has been deployed (there is no git remote), so the only proposals
  without an award would be local development rows.

## In scope

- New package `internal/xp`, the ledger:
  - rule identifiers: `RuleProposalCreated = "proposal_created"`,
    `SourceProposal = "proposal"`, and `ProposalCreatedPoints = 2`
  - `Award(ctx, tx pgx.Tx, a Event) (awarded bool, err error)`, which inserts
    one award row inside the caller's transaction. The
    `xp_events_one_award_per_source` partial unique index makes a repeat a
    no-op that returns `awarded=false`, never a second row.
- `proposal.PgStore.FindOrCreate` runs in one transaction:
  - It inserts the proposal. When the proposal is new, it records the
    proposer's `proposal_created` award (`source_type` `proposal`,
    `source_id` = the proposal id, 2 points), then commits.
  - If anything fails, nothing is written, so a client retry is safe.
  - A duplicate (`200`) or an unknown book (`404`) writes no XP.
- `openapi.yaml`: the `POST /v1/books/{id}/proposals` description says that a
  new proposal earns its proposer 2 XP once, and that a duplicate earns
  nothing. No request or response shape changes.

## Out of scope

- Reading XP: totals, levels, or any XP endpoint (Feature 11, Profile). The
  existing `user_xp` view is not queried yet.
- Reversing awards and the attendance rule (Feature 10). `Award` inserts
  awards only, never rows with `reverses_event_id`.
- Whether an admin's "add a book directly" proposal earns XP (Feature 7
  decides; it can call `xp.Award`).
- A backfill migration (user decision above).
- Votes and duplicate-as-vote (Feature 6).
- Any change to the proposal request, response, status codes, or validation.
- Open finding F-13 (no deadline on proposal store calls) and F-14 (no
  end-to-end evidence for the proposal store) stay open for `/fix` and a human
  Try-it-now run. This feature changes the same store, so its own Try it now
  covers F-14's paths too, but it does not close F-14 by itself.
- Database integration tests (not opted in).

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review.
`workflow.checkpointCommits` is `disabled`. `/complete` creates the single
feature commit on `feature/xp-ledger`. The change writes persisted user data
(the XP ledger) in a multi-statement transaction, so the configured
`when-sensitive` independent review applies before `/complete`.

## Build steps

- [x] **1. Ledger package.**
  - Add `internal/xp/queries.sql`:
    - `InsertAward :execrows`: `insert into xp_events (user_id, rule_key,
      source_type, source_id, points) values (...) on conflict (user_id,
      rule_key, source_type, source_id) where reverses_event_id is null do
      nothing`.
    - Check that sqlc 1.29 accepts this partial-index conflict target (it
      accepted the same form in `internal/proposal/queries.sql`). If it does
      not, use a bare `on conflict do nothing` with a comment. The table's
      other unique constraints are the identity PK, which a new row cannot
      violate, and `reverses_event_id`, which is NULL here.
  - Add a fourth `sql` entry to `sqlc.yaml`: queries `internal/xp/queries.sql`,
    package `xpdb`, out `internal/xp/xpdb`, `pgx/v5`, with the same
    `timestamptz` -> `time.Time` override. Regenerate with the sqlc Docker
    command from `AGENTS.md`. Never hand-edit the output.
  - `internal/xp/xp.go` (package comment here):
    - the three constants above, each with a doc comment. The comment on
      `ProposalCreatedPoints` notes that each event row stores its points, so
      changing the constant affects only new awards.
    - `Event{UserID int64, RuleKey, SourceType string, SourceID int64, Points
      int32}`, matching the generated parameter types (confirm `Points` is
      `int32` from `integer`).
    - `Award(ctx context.Context, tx pgx.Tx, e Event) (bool, error)`. It
      returns an error without touching the database when `Points == 0`
      (the column has `check (points <> 0)`). Otherwise it runs
      `xpdb.New(tx).InsertAward` and returns `rows == 1`, wrapping database
      errors. It takes `pgx.Tx`, not a pool, so an award is always written
      together with the action that earned it.
  - **Done when:** `go build ./...` and `go vet ./...` pass, the generated
    `internal/xp/xpdb` exists and builds, and a unit test shows that `Award`
    with `Points: 0` returns an error. That case never reaches the database,
    so a nil `pgx.Tx` is fine there.

- [x] **2. Award on proposal creation.**
  - `internal/proposal/store.go`:
    - `PgStore` gains `pool *pgxpool.Pool`. `NewStore(pool)` keeps its
      signature, so `main.go` is unchanged.
    - `FindOrCreate` follows `account.PgStore.CreateUserWithSession`: begin,
      `defer tx.Rollback(ctx)` (with the same comment), and run the queries
      through `s.q.WithTx(tx)`. Then:
      1. `CreateProposalIfAbsent`. The existing foreign-key -> `ErrBookNotFound`
         mapping is unchanged; the deferred rollback discards the aborted
         transaction.
      2. **New proposal:** `xp.Award` with `UserID: proposedBy`, `RuleKey:
         xp.RuleProposalCreated`, `SourceType: xp.SourceProposal`, `SourceID:`
         the new proposal id, and `Points: xp.ProposalCreatedPoints`. If
         `awarded` is false, return a wrapped error and roll back. A
         brand-new proposal id cannot already hold an award, because ids are
         never reused, so this path means a bug. Then commit and return
         `created=true`.
      3. **Conflict (`pgx.ErrNoRows`):** `GetOpenProposalForBook` in the same
         transaction. Under READ COMMITTED each statement sees rows committed
         before it started, so it sees the conflicting row. Commit (or let the
         rollback end the read-only transaction) and return `created=false`.
         No award. Keep the existing Feature 7 comment on the no-row case.
    - Update the `FindOrCreate` doc comment to say the award is part of the
      same transaction.
  - `internal/proposal/proposal.go`: update the `Store.FindOrCreate` interface
    comment to say a created proposal also records the proposer's XP award.
    The service and handler code do not change.
  - `openapi.yaml`: add to the `POST /v1/books/{id}/proposals` description
    that a new proposal (`201`) earns the proposer 2 XP, recorded once per
    proposal, and that a `200` duplicate earns nothing.
  - **Done when:**
    - `go build ./...`, `go vet ./...`, and `go test ./...` pass. The existing
      proposal service and handler tests are unchanged and still pass.
    - SQL-level evidence, if Docker is available: on a throwaway `postgres:17`
      container with every migration's Up section applied (00001 and 00002),
      run the statements by hand.
      - A first `InsertAward` for a proposal reports `INSERT 0 1`, and the
        same award again reports `INSERT 0 0`.
      - An `UPDATE` or `DELETE` on `xp_events` is rejected by the append-only
        trigger.
      - `user_xp` shows 2 for the proposer.
    - Record whether this ran and its result in this spec.
  - **Evidence recorded during `/implement` (2026-11-26):**
    - `go build ./...`, `go vet ./...`, and `go test -count=1 ./...` passed
      (account, api, book, config, proposal, xp). sqlc 1.29 accepted the
      partial-index conflict target; `Points` generated as `int32`.
    - SQL check ran on a throwaway `postgres:17` container with the Up
      sections of 00001 and 00002 applied:
      - in one transaction, the proposal insert returned id 1 and the award
        reported `INSERT 0 1`; commit
      - the same award again reported `INSERT 0 0`
      - a transaction whose award failed (zero points, `xp_events_points_check`)
        rolled back, leaving 0 proposals for that book
      - `UPDATE` and `DELETE` on `xp_events` both failed with `xp_events is
        append-only: insert a reversing event instead`
      - `xp_events` held one row `(1, proposal_created, proposal, 1, 2,
        NULL)`, and `user_xp` showed 2 for user 1 and 0 for user 2
    - This proves the SQL and the database guards, not the Go transaction in
      `PgStore.FindOrCreate`, which no automated test exercises.

- [x] **3. Final gate.**
  - **Done when:** `gofmt -l .` prints nothing, and `go vet ./...` and
    `go test ./...` pass. Record whether a live smoke test was run. It is not
    run by `/implement`, which does not rebuild or start servers. The
    `## Try it now` steps cover it: propose a book (201), propose it again as
    another member (200), and query `xp_events` in psql to show exactly one
    `proposal_created` row for that proposal, with 2 points for the first
    member.
  - **Evidence recorded during `/implement` (2026-11-26):** `gofmt -l .`
    printed nothing; `go vet ./...` and `go test -count=1 ./...` passed. The
    live smoke test was **not run** (`/implement` does not rebuild or start
    servers; the Compose `api` container predates this branch). The
    `## Try it now` steps remain for a person to run.

## Files / areas

- `internal/xp/` (new): `xp.go`, `xp_test.go`, `queries.sql`, `xpdb/`
  (generated)
- `internal/proposal/store.go`: transaction + award
- `internal/proposal/proposal.go`: interface comment only
- `sqlc.yaml`: fourth `sql` entry
- `openapi.yaml`: one description
- No migration. `xp_events`, its partial unique index
  `xp_events_one_award_per_source`, the append-only trigger, and `user_xp`
  already exist in `internal/database/migrations/00001_initial_schema.sql`.

## Data / contracts

Table `xp_events` (existing, append-only by trigger): `id bigint identity`,
`user_id bigint not null -> users`, `rule_key text not null`, `source_type
text not null`, `source_id bigint not null` (no FK), `points integer not null
check (points <> 0)`, `reverses_event_id bigint unique -> xp_events`,
`created_at timestamptz default now()`. Partial unique index
`xp_events_one_award_per_source` on `(user_id, rule_key, source_type,
source_id) where reverses_event_id is null`.

The award row written by this feature:

| Column | Value |
|---|---|
| `user_id` | the proposal's `proposed_by` (the session caller) |
| `rule_key` | `proposal_created` |
| `source_type` | `proposal` |
| `source_id` | the new proposal's `id` |
| `points` | `2` |
| `reverses_event_id` | `NULL` |

Rules:

- **Atomicity:** the proposal row and its award commit together or not at
  all.
- **No double awards:** the award is written only on the path that inserted a
  new proposal. The partial unique index is the database guard, and a repeat
  insert is a no-op.
- The trusted actor is unchanged: `proposed_by` comes from the session.
- The `rule_key` and `source_type` strings are locked by the overview ("XP
  ledger shape"). Feature 10 adds `attendance_confirmed` / `attendance`.
- A re-proposal of an already-read book is a new proposal row with a new id,
  so it earns a new award. That needs the club to have finished the book, so
  it cannot be farmed.
- A removed member's events stay (soft delete). `user_xp` already excludes
  removed members.

API: no new routes and no shape changes. Only the documentation of
`POST /v1/books/{id}/proposals` changes.

## Testing

- `go test ./...`: the new `internal/xp/xp_test.go` covers the zero-points
  guard. The existing `account`, `api`, `book`, `config`, and `proposal` tests
  must still pass unchanged.
- The award SQL, the transaction, and the unique-index no-op have no unit
  test. There are no DB integration tests (not opted in), and the proposal
  fake store is untouched. Evidence comes from the step 2 SQL check and the
  human Try-it-now run. Do not claim they are tested otherwise.
- The race detector is not available locally (see `AGENTS.md`).
- Baseline at spec time (2026-11-26): `go build ./...`, `go vet ./...`, and
  `go test -count=1 ./...` pass on `master` at `941292b`.

## Notes for the AI

- Keep `internal/xp` small: constants, `Event`, `Award`. No service, store
  interface, or HTTP handler. Nothing reads XP until Feature 11.
- `internal/proposal` imports `internal/xp`; `xp` imports nothing from
  `proposal`.
- Do not change `NewStore`'s signature or `main.go`.
- `xp_events` has an append-only trigger. Never generate an UPDATE or DELETE
  query for it.
- On the conflict path, either commit the read-only transaction or let the
  deferred rollback end it. Both are correct; prefer commit for symmetry and
  say so in a comment if you choose rollback.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":13430,"specSha256":"b674c34114ce3b39405bc0bf78e388fbb7425e2d6be7fd5fa2a034f0c8772c1f","branch":"refs/heads/feature/xp-ledger","head":"96cf652cddf37f6ca6e8fa60162167d4c02a375b","baseRef":"refs/heads/master","baseCommit":"941292bf95ba13dad4ed7b908464fe3ce21007bb","sourceTree":"a16a49d8dede06da3b20b34c541f6b699e0aac19","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 96cf652cddf37f6ca6e8fa60162167d4c02a375b
**Base commit:** 941292bf95ba13dad4ed7b908464fe3ce21007bb
**Base ref:** master
**Spec hash:** b674c34114ce3b39405bc0bf78e388fbb7425e2d6be7fd5fa2a034f0c8772c1f
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-27T02:52:18Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-27T02:56:30Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`: pass (equals Target commit)
- `git merge-base master HEAD`: pass (equals Base commit)
- `sha256sum blueprint/context/current-feature.md`: pass (equals Spec hash; spec is tracked, no snapshot)
- `git status --porcelain --untracked-files=all`: pass (only `blueprint/context/review.md` differs from the target)
- `gofmt -l .`: pass (no output)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test -count=1 ./...`: pass (account, api, book, config, proposal, xp)
- `docker run --rm --network none -v <repo>:/src:ro sqlc/sqlc:1.29.0 diff` (cached image, read-only mount, no network): pass (generated code matches the queries)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)
- Live HTTP smoke test (`docker compose up --build` + Try-it-now): unavailable (reviewer does not start servers)

### Evidence

- Reviewed the full delta `941292b..96cf652`: `internal/xp/{xp.go,xp_test.go,queries.sql}`, `internal/proposal/{store.go,proposal.go}`, `sqlc.yaml`, `openapi.yaml`, and the spec. Generated `internal/xp/xpdb` was excluded from line-level review. `sqlc diff` confirms it matches `internal/xp/queries.sql`. The `InsertAward` parameter types (int64, string, string, int64, int32) match the `xp_events` columns (00001_initial_schema.sql:215-224).
- Spec conformance: every in-scope item is present. `NewStore`'s signature and `main.go` are unchanged. The service, handler, and their tests are unchanged. `xp` imports nothing from `proposal`. No UPDATE or DELETE query is generated for `xp_events`. `go.mod` is unchanged.
- Atomicity: `FindOrCreate` (store.go:40-91) begins a transaction and defers `Rollback`, following the `account.PgStore.CreateUserWithSession` pattern. It runs both inserts through `s.q.WithTx(tx)` and `xp.Award(ctx, tx, ...)`. An award error, `awarded == false`, the FK -> `ErrBookNotFound` path, and any other insert error all return before `Commit`, so the deferred rollback discards the proposal.
- Double awards: the award runs only on the `created` branch. The conflict branch (`pgx.ErrNoRows`) only reads. The `on conflict (...) where reverses_event_id is null` target matches the partial index `xp_events_one_award_per_source` (00001:228-230).
- Concurrency (READ COMMITTED): a concurrent same-book insert waits on the in-flight transaction's speculative index entry. After that commits, it gets no row, and the next statement's `GetOpenProposalForBook` sees the committed row. If it aborts, the waiter inserts. The only new lock is FOR KEY SHARE on the proposer's `users` row (FK), which the proposal insert already took, now held until commit. There is a single row per transaction, so there is no new lock-order cycle with `ChangeMember`.
- Security: the award's `user_id` is the session caller (`proposedBy`). Points and rule strings are constants, and all SQL is parameterized through sqlc. Internal errors (including the `already awarded` bug branch) reach clients only as the generic `500 internal` (proposal/handler.go:114-116).
- Performance: one extra single-row insert per new proposal, with no loops or unbounded work. The transaction spans two statements with no network calls inside.
- OpenAPI: the `POST /v1/books/{id}/proposals` description states 2 XP for `201`, once per proposal, and nothing for a `200` duplicate. Request and response shapes are unchanged.

### Findings

- F-15 [P3] open - Award's rows-to-awarded mapping has no unit test (new)
- F-13 [P3] open - re-examined; line references updated, still open
- F-14 [P3] open - re-examined; gap now includes the transaction and XP award, still open
- No P0 or P1 finding is open or fixed.

### Remaining risk

- Race detector unavailable (`go test -race ./...` needs cgo; this machine has `CGO_ENABLED=0`).
- Live HTTP smoke test not run: the Go transaction in `PgStore.FindOrCreate` (201 writes exactly one 2-point `proposal_created` row; a 200 or 404 writes none) has no automated or end-to-end evidence (F-14). Only the builder's hand-run SQL on `postgres:17` is recorded.
- No database integration tests (not opted in), so the rollback-on-award-failure path is proven only at the SQL level.
- Product question, not a defect: any member can add books (`POST /v1/books`) and propose each new one for 2 XP. The per-source index stops repeat payouts, but nothing limits awards across many new books. That is acceptable for one friends' club where admins remove members, but Feature 11 may want to revisit it before levels become visible.
- Store calls still have no deadline (F-13). A stalled database now also blocks concurrent proposals for the same book until the request ends.

## Try it now

Run or do (Docker Desktop running and `.env` copied from `.env.example`; you rebuild and start the stack):

```
docker compose up --build
```

Then, in Git Bash:

```bash
signup() { curl -s -X POST localhost:8080/v1/users -H 'Content-Type: application/json' \
  -d "{\"email\":\"$1\",\"password\":\"secret\",\"display_name\":\"$2\"}" | sed 's/.*"token":"\([^"]*\)".*/\1/'; }
A=$(signup xp-a@example.com XP-A); B=$(signup xp-b@example.com XP-B)
BOOK=$(curl -s -X POST localhost:8080/v1/books -H "Authorization: Bearer $A" -H 'Content-Type: application/json' \
  -d '{"title":"El Aleph","author":"Jorge Luis Borges"}' | sed 's/.*"id":"\([0-9]*\)".*/\1/')
curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:8080/v1/books/$BOOK/proposals -H "Authorization: Bearer $A" \
  -H 'Content-Type: application/json' -d '{}'
curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:8080/v1/books/$BOOK/proposals -H "Authorization: Bearer $B" \
  -H 'Content-Type: application/json' -d '{}'
docker compose exec db psql -U mate -d mate_literario -c \
  "select u.email, e.rule_key, e.source_type, e.points from xp_events e join users u on u.id = e.user_id
   join proposals p on p.id = e.source_id where p.book_id = $BOOK;"
```

Expected:

```
201
200
         email          |     rule_key     | source_type | points
------------------------+------------------+-------------+--------
 xp-a@example.com       | proposal_created | proposal    |      2
(1 row)
```

(If these emails or this book already exist from an earlier run, change them.)

This proves:

Creating a proposal records exactly one 2 XP `proposal_created` award for the
proposer, and a second member's duplicate proposal (`200`) adds no XP row.
Running it also gives open finding F-14 its end-to-end evidence.
