# Feature: Delete proposals

**From build-plan:** feature 26
**Build attempt:** 1
**Branch:** feature/delete-proposals
**Status:** verified

## Goal

An admin can delete a proposal the club has not picked yet, such as a mistake
or spam, with `DELETE /v1/proposals/{id}`. The proposal and its votes are
removed, the proposer's XP for it is reversed, and the book goes too when
nothing else uses it, all or nothing. Today this
needs hand-written SQL that has to get the order and the XP right.

## In scope

- `DELETE /v1/proposals/{id}`, admin only, for a proposal in
  `reading_proposal`. Answers `204` with no body.
- In one transaction: lock the proposal, delete its votes, delete the
  proposal, and reverse the proposer's `proposal_created` award.
- In the same transaction, delete the book unless it has another proposal, a
  file, a rating, or a comment (a soft-deleted comment counts). Revised at the
  user's request on 2026-12-16; steps 1 to 4 were built with the book kept.
- A `currently_reading` or `already_read` proposal is refused with `409`
  `proposal_already_picked` (a new error code) and nothing changes.
- Correct the code comments and reference docs that say proposals are never
  deleted.
- `openapi.yaml` documents the operation and the new code.

## Out of scope

- Deleting a picked or finished proposal, or moving a proposal back to
  `reading_proposal`. Attendance, reviews, and the club's history depend on
  picked proposals.
- Members deleting or withdrawing their own proposals.
- Deleting a book on its own, or deleting a book's files, reviews, or past
  readings so that the book can go. There is no code to remove objects from
  Supabase Storage.
- A soft delete, an undo, or a record of who deleted the proposal.
- Editing books or reading dates (feature 27).
- Any migration. Applied migrations, including the comment in 00001, are not
  edited.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then one review at the
end. `workflow.checkpointCommits` is `disabled`: no commits between steps;
`/complete` makes the feature commit. After each step run `gofmt -l .`,
`go vet ./...`, and `go test ./...`; all must be clean before the next step.

## Build steps

- [x] **1. Delete rule and store.** In `internal/proposal/queries.sql` add
  `proposed_by` to `GetProposalForUpdate`, and add `DeleteProposalVotes :exec`
  (by `proposal_id`) and `DeleteProposal :exec` (by `id`). Regenerate with
  sqlc. Add `ErrAlreadyPicked` ("the club has already picked this proposal")
  and `Delete(ctx, id) error` to the `Store` interface, implement it in
  `PgStore`, and add `Service.Delete(ctx, caller, id) error`, which returns
  `ErrForbidden` for a non-admin before calling the store. Add `Delete` to
  the test fake with the same rules. **Done when** service tests cover the
  admin, non-admin, unknown id, and both picked statuses, and the three
  checks pass.
- [x] **2. Route and API reference.** Register
  `DELETE /v1/proposals/{id}` in `proposal.Handler`, and map
  `ErrAlreadyPicked` to `409` `proposal_already_picked` in
  `writeServiceError`. In `openapi.yaml` add the `deleteProposal` operation
  and add the code to the error table. **Done when** handler tests assert
  every row of the contract table below, each `$ref` used by the operation
  resolves, and the three checks pass.
- [x] **3. Correct the "never deleted" notes.** Update the places listed under
  Files / areas to say that only an open proposal can be deleted and a picked
  one never is. Two of them are in `queries.sql` files, so regenerate sqlc.
  **Done when** `grep -rniE "proposals? .*never deleted|never deleted.*proposal|cannot be withdrawn" internal blueprint/reference`
  matches only migration 00001 and notes about picked proposals, the
  regenerated diff is comments only, and the three checks pass.
- [x] **4. Live check.** The repo has no database tests, so the SQL is proven
  only here. Against the local Docker Compose stack: create a proposal, add a
  second member's vote, then delete it as an admin. **Done when** the call
  returns `204`; the proposal and its votes are gone; `xp_events` holds the
  award plus one reversing row of `-2`, and the proposer's profile XP dropped
  by 2; a second delete returns `404`; the book still loads and can be
  proposed again with a new award; and deleting a picked proposal returns
  `409` with its row, votes, and XP unchanged. If Docker is unavailable, say
  so and leave this step unchecked.
  *Result:* run on 2026-12-16 over HTTP against a throwaway `postgres:17`
  container (goose applied 00001 to 00007) instead of the local Compose
  database, whose data was left alone. Every point above held. Also checked:
  `401` and `403` change nothing; an attendance left by a manual reopen makes
  the delete answer `500` with the proposal, votes, and XP intact; a reopened
  direct add with no award is deleted; a delete waiting on a pick answers
  `409`; a vote waiting on a delete answers `404`; and eight simultaneous
  deletes give one `204`, seven `404`s, and one reversal.
- [x] **5. Delete the book too.** In `internal/proposal/queries.sql` add
  `LockBook :exec` (`for update`) and `DeleteBookIfUnused :exec`, and call
  them in `PgStore.Delete` after the proposal is deleted. Handle a book
  disappearing mid-request: starting a reading by `book_id` and saving an
  uploaded file answer `404` `book not found`, and `book.FindOrCreate`
  inserts again. Update the comments and docs that say books are never
  deleted. **Done when** the three checks pass and a live run against a
  throwaway database shows: an unused book is gone (`404`) and can be added
  and proposed again; a book with an earlier finished reading, a file, a
  rating, or a comment stays; and the races below give the stated answers.
  *Result:* run on 2026-12-16 over HTTP against a throwaway `postgres:17`
  container, with a local stub in place of Supabase Storage. Every point held,
  with no server error logged. The rating and the comment were inserted with
  SQL, since the API refuses reviews of a book that was never picked.
  `book.FindOrCreate`'s retry was not reached: adding the same book during a
  delete waited and then inserted at once (`201`, new id).

## Files / areas

- `internal/proposal/`: `queries.sql`, `proposaldb/` (generated),
  `proposal.go`, `store.go`, `handler.go`, `proposal_test.go`,
  `handler_test.go`
- `internal/proposal/reading_store.go`, `internal/book/store.go`,
  `internal/bookfile/store.go` (step 5)
- `openapi.yaml`
- Comment corrections (step 3):
  - `internal/proposal/store.go`: in `FindOrCreate`, a missing open proposal
    after a conflict can now also mean an admin deleted it
  - `internal/attendance/store.go`: `List`
  - `internal/comment/store.go` and `internal/comment/queries.sql`
  - `internal/rating/store.go` and `internal/rating/queries.sql`
  - `blueprint/reference/schema.sql` and `blueprint/reference/schema.md`
- Generated by sqlc: `commentdb/`, `ratingdb/`

## Data / contracts

`DELETE /v1/proposals/{id}`, operation `deleteProposal`, tag Proposals. No
request body is read. Checks run in the order documented in `openapi.yaml`:

| Case | Answer |
|---|---|
| No valid token | `401` `unauthenticated` |
| Id is not a positive integer | `404` `not_found`, `proposal not found` |
| Caller is not an admin | `403` `forbidden`, whether or not the id exists |
| Unknown or already deleted id | `404` `not_found`, `proposal not found` |
| Proposal is `currently_reading` or `already_read` | `409` `proposal_already_picked`, `the club has already picked this proposal` |
| Proposal is `reading_proposal` | `204`, no body |
| Unexpected failure | `500` `internal`, nothing changed |

The delete is permanent, so repeating it answers `404`, like `removeMember`.

**Transaction:** `GetProposalForUpdate` locks the row first, then the status
is checked, then votes are deleted, the proposal is deleted, and
`xp.Reverse` is called with the stored `proposed_by`,
`xp.RuleProposalCreated`, `xp.SourceProposal`, and the proposal id. Commit
only when all of them succeed.

**XP:** the ledger is append-only, so the award row stays and a reversing row
is added. Voters earned nothing, so nothing is reversed for them. The reversal
also applies when the proposer has been removed. When `xp.Reverse` reports
there was nothing to reverse, the delete still succeeds: the API always
creates an open proposal with its award, but a proposal reopened by hand in
SQL may have none, and that should not block deleting it.

**Concurrency:** the row lock settles every race with existing code.

- A vote or pick that waits on the lock finds no row and answers `404`.
- A delete that waits on a pick sees the new status and answers `409`.
- The book row is locked before it is checked, so a proposal or file added at
  the same moment either lands first and keeps the book, or finds no book.
- Proposing the same book during a delete answers `404` `book not found` when
  the book went too, and otherwise inserts a new proposal.
- Starting a reading by `book_id` during a delete answers `404` `book not
  found` when the book went too, and otherwise adds the book directly.
- An upload that finishes after the book is deleted answers `404`; its stored
  object is left unused.

## Testing

- Service: an admin deletes an open proposal; a non-admin gets `ErrForbidden`
  and the store is not called; unknown id; both picked statuses; a store
  failure is wrapped.
- Handler: every row of the contract table, including `403` for a non-admin
  on an unknown id, an empty body on `204`, and the missing-identity `500`
  other routes test.
- `go test ./...` is the gate. The SQL, the transaction, and the XP reversal
  are covered only by the live check in step 4.

## Notes for the AI

- Follow `attendance.PgStore.Unconfirm` for the transaction and reversal, with
  one difference: a missing award is not an error here (see XP above).
- `GetProposalForUpdate` is shared with starting and finishing a reading;
  adding a column must not change their behavior.
- Attendances are not deleted. An open proposal has none through the API. If
  one was left by a manual reopen, the foreign key rolls the delete back,
  which is the safe result.
- Never hand-edit generated code; use the sqlc command in `AGENTS.md`.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":10305,"specSha256":"7a6fcec09507193768cad0620d8313b680fc513746d18e5bcfee87fc8f9352da","branch":"refs/heads/feature/delete-proposals","head":"680a373a0843f260c161394917a15499e1a83518","baseRef":"refs/heads/main","baseCommit":"ed652461013455f87f6debcf117c4dd357fd01e0","sourceTree":"a99141a2d93435332613f399a28004d4a9d09884","landing":"local-merge","absentOptional":[]} -->

## Findings

### 26/F-10 [P3] closed - Book catalog has no recorded evidence for its SQL find-or-create path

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
Re-examined 2026-12-16 by /audit independent (scope: current, Feature 26,
target 680a373): closed. The missing evidence now exists. Over HTTP
through the real binary against the reviewer's own throwaway `postgres:17`
(goose applied 00001-00007): `POST /v1/books` answered `201`; the same title
and author in other case and with extra spaces answered `200` with the same
id, spelling and `created_by`; `GET` by id answered `200`. The reviewer also
ran the new retry in `FindOrCreate` (a delete landing exactly between the
insert and the lookup): it inserted a new book, no error.

### 26/F-14 [P3] closed - Proposal store has no end-to-end evidence through PgStore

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
Re-examined 2026-12-16 by /audit independent (scope: current, Feature 26,
target 680a373): closed. Both remaining requests were observed over HTTP
through the real binary against the reviewer's own throwaway `postgres:17`
(goose applied 00001-00007): proposing an unknown book answered `404`
`book not found`, and a blank pitch came back as `null` in a `201`.

### 26/F-26 [P2] closed - The attendance transactions that award and reverse XP have never been executed against a database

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
Re-examined 2026-12-16 by /audit independent (scope: current, Feature 26,
target 680a373): closed. The suggested sequence was run over HTTP
through the real binary against the reviewer's own throwaway `postgres:17`
(goose applied 00001-00007), reading `xp_events` after each call: confirm
wrote event 2, `+10` for attendance 1; confirm again wrote nothing;
un-confirm wrote event 3, `-10`, with `reverses_event_id` 2; un-confirm again
wrote nothing; confirm again wrote event 4, a new `+10` for attendance 3. The
profile then showed 1 book attended and the right total. The rollback when
`Award` or `Reverse` reports false is still checked by reading only; see F-15
and F-29 for the unit-test side.

### 26/F-56 [P3] closed - Migration 00006 has never been applied by goose, though step 2's done-when says the server started with it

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
**Resolution:** Re-examined 2026-12-16 by /audit independent (scope: current, Feature 26,
target 680a373): closed. Goose applied 00001 to 00007 to an empty throwaway
`postgres:17` at server start (log: `migrations applied`, versions 1-7;
`goose_db_version` 7), and the server then listened and served requests,
including the attendance routes (see F-26).

### 26/F-62 [P3] closed - Migration 00007 and the moved start/finish store paths have never run through goose or HTTP, though step 3 is checked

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
Re-examined 2026-12-16 by /audit independent (scope: current, Feature 26,
target 680a373): closed. Goose applied 00007 at server start on a throwaway
`postgres:17` (see F-56). Over HTTP on that schema: start by `proposal_id`
`201` with the picked fields set, finish `200` with `ends_on` set, finish
again `200` with the date kept, start by `book_id` `201`, get `200`, and the
library `200` for each status with the right entries. Goose ran on an empty
database, so copying existing readings is covered only by the rolled-back run
recorded above.

## Independent review

**Status:** passed
**Target commit:** 680a373a0843f260c161394917a15499e1a83518
**Base commit:** ed652461013455f87f6debcf117c4dd357fd01e0
**Base ref:** main
**Spec hash:** 7a6fcec09507193768cad0620d8313b680fc513746d18e5bcfee87fc8f9352da
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-12-17T00:42:47Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-17T00:47:33Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

## Handoff

Review the active spec and the complete `ed652461013455f87f6debcf117c4dd357fd01e0..680a373a0843f260c161394917a15499e1a83518` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

## Commands

- `gofmt -l .`: pass (no files listed)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test -count=1 ./...`: pass
- `go test -count=1 -cover ./internal/proposal`: pass (50.4% of statements)
- `sqlc generate` (sqlc/sqlc:1.29.0, on a copy of the target outside the repo): pass (output identical to the committed code)
- `go test -count=1 -run TestZ -v ./internal/proposal` (temporary reviewer tests in that copy, against a throwaway `postgres:17`): pass (5 tests)
- HTTP requests with `curl` to the built binary against the same container: pass (no error logged)
- `go test -race ./...`: unavailable (no cgo on this machine)

## Evidence

- Delete of an open proposal: proposal and votes gone, one reversing XP row, sum 0, unused book gone. Same for a removed proposer.
- Book kept when it has a file, a rating, a soft-deleted comment, or an earlier finished proposal.
- Picked and finished proposals refused with nothing changed; a leftover attendance rolls the whole delete back.
- Forced interleavings: vote, pick, start by book, new proposal, file save, attendance confirm, catalog add, and a second delete, each waiting on an uncommitted delete; a delete waiting on a pick and on a file insert; deletes landing between the two statements of both `FindOrCreate` functions and of `StartFromBook`. All gave the answers in the spec.
- 150 rounds of nine concurrent calls: no deadlock, no unexpected error, and the XP ledger matched the surviving proposals.
- Real server: `401` without a token, `403` for a member on a known and an unknown id, `404` for a malformed id, `204` with an empty body, `404` on repeat, `409` for a picked and a finished proposal.
- The admin rule is enforced in the service from the session identity; all SQL is parameterized.
- The user's Compose containers and volume were not touched.

## Findings

- F-63 (P3, new, open)
- F-64 (P3, new, open)
- F-10, F-14, F-26, F-56, F-62 closed: the missing database or HTTP evidence was produced in this pass
- F-11, F-12, F-13, F-16, F-19, F-40, F-55 re-examined, still open (P3)

## Remaining risk

- `go test -race ./...` is unavailable here; the change adds no goroutines.
- The SQL, locks, and races are not covered by `go test ./...`; a later regression would not be caught automatically (F-19).
- An upload that finishes after its book is deleted leaves an unused object in the private bucket, as the spec accepts. No real Supabase call was made.
- The book delete is permanent and leaves no record of who did it, as the spec accepts.
