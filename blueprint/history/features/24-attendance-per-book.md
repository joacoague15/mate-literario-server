# Feature: Attendance per book

**From build-plan:** feature 24
**Build attempt:** 1
**Branch:** feature/attendance-per-book
**Status:** verified

## Goal

Attendance attaches to a picked proposal instead of a meeting: one attendance
per member per proposal that is `currently_reading` or `already_read`. Only
admins confirm or un-confirm; any member can see who attended. The `meetings`
table, the `internal/meeting` package, and every meeting endpoint are removed,
and the profile counts books attended instead of meetings attended.

## In scope

- Remove meetings: the `internal/meeting` package (handler, service, store,
  sqlc output, tests), its `sqlc.yaml` entry, its wiring in `main.go`, its
  routes, and its OpenAPI paths, schemas, parameters, responses, tag, and the
  `reading_finished` error code (only meetings use it).
- A new goose migration `00006_attendance_per_proposal.sql` that drops
  `meetings` and moves `attendances` from `meeting_id` to `proposal_id`.
- Attendance routes move under the proposal:
  - `PUT /v1/proposals/{id}/attendances/{user_id}` - confirm (admin only)
  - `DELETE /v1/proposals/{id}/attendances/{user_id}` - un-confirm (admin only)
  - `GET /v1/proposals/{id}/attendances` - list (any member)
- Confirming requires the proposal to be `currently_reading` or `already_read`.
- Profile: `meetings_attended` becomes `books_attended`.
- Docs in the same change: `openapi.yaml`, `blueprint/reference/schema.md`,
  `blueprint/reference/schema.sql`.

## Out of scope

- `club_readings` and the reading endpoints (`/v1/readings/...`): feature 25.
  `club_readings` stays exactly as it is here.
- Any meeting date, time, or place replacement. No such data is kept.
- XP amounts or rules: the attendance award stays `attendance_confirmed`,
  source `attendance`, same points.
- Library responses (they do not include attendance or meetings).
- `blueprint/context/project-overview.md` (generated; already describes the
  target model).

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review
of the whole feature. `workflow.checkpointCommits` is `disabled`: no commits
between steps; `/complete` makes the single feature commit. After each step run
`gofmt -l .`, `go vet ./...`, `go build ./...`, and `go test ./...`; all must be
clean before the next step.

## Build steps

- [x] **1. Remove meetings from the code.**
  Delete `internal/meeting/` entirely. Remove its entry from `sqlc.yaml` and its
  import, constructor, and `Register` call from `main.go`. In `openapi.yaml`
  remove the `Meetings` tag, `/v1/readings/{id}/meetings`, `/v1/meetings/{id}`,
  the `Meeting`, `MeetingRequest`, and `MeetingList` schemas, the
  `reading_finished` row of the error table, and `listMeetings` from the
  pagination paragraph. Keep the `MeetingID` parameter and `MeetingNotFound`
  response for now: the attendance paths still use them until step 2. The
  `meetings` table still exists after this step.
  **Done when:** `go build ./...` and `go test ./...` pass, `grep -rn "internal/meeting" --include=*.go .`
  finds nothing, and `GET /v1/meetings/1` would hit the unknown-path 404 (no
  route registered).

- [x] **2. Migration and attendance moved to proposals.**
  Add `internal/database/migrations/00006_attendance_per_proposal.sql` (see
  Data / contracts). Rewrite `internal/attendance/queries.sql` against
  `proposal_id`, regenerate sqlc, and update `store.go`, `attendance.go`,
  `handler.go`, and both test files:
  - `LockMeeting` becomes `LockProposal`: `select status from proposals where id = $1 for update`.
    No row is `ErrProposalNotFound`. Confirm and Unconfirm both take this lock
    first, so attendance changes on one proposal run one after another (same
    reasoning as the meeting lock it replaces).
  - Confirm: after the lock, a `reading_proposal` status returns
    `ErrProposalNotPicked`; then the existing active-member check, insert, and
    XP award run unchanged.
  - Unconfirm: no status check (a proposal never picked has no attendances, so
    it is a no-op `204`). A removed member's attendance can still be
    un-confirmed.
  - List: `ProposalExists` replaces `MeetingExists`; an unpicked proposal
    returns an empty list.
  - Errors: `ErrMeetingNotFound` becomes `ErrProposalNotFound`
    (`"proposal not found"`); add `ErrProposalNotPicked`
    (`"attendance can be confirmed only once the club is reading this book or has read it"`),
    mapped to `409` code `proposal_not_picked`.
  - `Attendance.MeetingID` becomes `ProposalID`; JSON `meeting_id` becomes
    `proposal_id`.
  - Routes as in In scope. Admin check stays in the service; check order stays
    as today (401, then path ids, then 403, then not-found / conflict).
  In `openapi.yaml` move the three attendance operations to the new paths,
  replace `MeetingID` / `MeetingNotFound` with the existing `ProposalID` /
  `ProposalNotFound` components (delete the meeting ones), rename the field in
  the `Attendance` schema, document the `409`, and add `proposal_not_picked` to
  the error table. Update the package doc comments in `internal/attendance`.
  **Done when:** `go test ./...` passes with the new and updated tests in
  Testing; `sqlc generate` leaves no diff after a second run; with
  `docker compose up -d db` and `go run .`, the server logs the migration as
  applied and starts.

- [x] **3. Profile counts books attended.**
  In `internal/profile/queries.sql` rename the column to `books_attended`
  (same `count(*)` of the member's attendances; one row per proposal now, so it
  counts books). Regenerate sqlc and rename through `profile.go`, `store.go`,
  `handler.go` (`json:"books_attended"`), the tests, and the package doc. In
  `openapi.yaml` rename the field in the profile schema and its `required`
  list, and change the "meetings attended" wording in the profile and
  current-member descriptions.
  **Done when:** `go test ./internal/profile/` passes with a handler test
  asserting `"books_attended"` and no `meetings_attended` key;
  `grep -rn "meetings_attended\|MeetingsAttended" internal openapi.yaml` finds
  nothing.

- [x] **4. Reference docs.**
  Update `blueprint/reference/schema.sql` (drop the `meetings` table and its
  index; `attendances` with `proposal_id references proposals (id)`, unique
  `(proposal_id, user_id)`, comment naming the Go status rule) and
  `blueprint/reference/schema.md` (diagram: drop `meetings`, add
  `proposals ||--o{ attendances`; tables, relationships, the one-attendance
  rule, a Go rule "Attendance only on a picked proposal", and the profile
  decision "meetings attended" -> "books attended"). `club_readings` stays in
  both files.
  **Done when:** `grep -n -i "meeting" blueprint/reference/schema.md blueprint/reference/schema.sql openapi.yaml`
  finds only the `schema.md` decision on record that meetings were removed, and the `attendances` definition in `schema.sql` matches the
  table the migration produces.

## Files / areas

- Delete: `internal/meeting/` (all files, including `meetingdb/`)
- `main.go`, `sqlc.yaml`
- `internal/database/migrations/00006_attendance_per_proposal.sql` (new)
- `internal/attendance/`: `queries.sql`, `attendancedb/` (regenerated),
  `attendance.go`, `store.go`, `handler.go`, `attendance_test.go`,
  `handler_test.go`
- `internal/profile/`: `queries.sql`, `profiledb/` (regenerated), `profile.go`,
  `store.go`, `handler.go`, tests
- `openapi.yaml`
- `blueprint/reference/schema.sql`, `blueprint/reference/schema.md`

## Data / contracts

### Migration `00006_attendance_per_proposal.sql`

No production data exists, so attendance rows are not carried over. The table
is altered in place rather than dropped and recreated: its identity sequence
keeps counting, so attendance ids are never reused. That matters on local
databases, where `xp_events` already holds awards keyed by old attendance ids
and cannot be deleted (trigger); a reused id would hit the award's unique index
and fail the confirm.

```sql
-- +goose Up
delete from attendances;
alter table attendances
    drop column meeting_id,                       -- drops unique (meeting_id, user_id)
    add column proposal_id bigint not null references proposals (id),
    add constraint attendances_one_per_member unique (proposal_id, user_id);
drop table meetings;

-- +goose Down
create table meetings (
    id              bigint generated always as identity primary key,
    club_reading_id bigint      not null references club_readings (id),
    scheduled_at    timestamptz not null,
    location        text,
    created_by      bigint      not null references users (id),
    created_at      timestamptz not null default now()
);
create index meetings_reading_idx on meetings (club_reading_id, scheduled_at);
delete from attendances;
alter table attendances
    drop column proposal_id,
    add column meeting_id bigint not null references meetings (id),
    add constraint attendances_meeting_id_user_id_key unique (meeting_id, user_id);
```

`00001` declares the old constraint unnamed (`unique (meeting_id, user_id)`),
so Postgres named it `attendances_meeting_id_user_id_key`; Down restores that
name. `attendances_user_id_idx` is kept.
On a local database, old attendance awards stay in `xp_events` unreversed; run
`docker compose down -v` for a clean local database if that matters.

### `attendances` after the migration

| Column | Type | Rule |
|---|---|---|
| `id` | `bigint` identity PK | Never reused; XP events point at it |
| `proposal_id` | `bigint not null` | FK `proposals (id)` |
| `user_id` | `bigint not null` | FK `users (id)` |
| `confirmed_by` | `bigint not null` | FK `users (id)`; the admin |
| `confirmed_at` | `timestamptz not null default now()` | |

Unique `(proposal_id, user_id)`. The status rule (`currently_reading` or
`already_read`) is Go, checked under the proposal row lock. Status only moves
forward, so a proposal seen as picked cannot become unpicked.

### HTTP

| Method and path | Who | Success | Errors |
|---|---|---|---|
| `PUT /v1/proposals/{id}/attendances/{user_id}` | Admin | `200` Attendance (existing one when already confirmed, no second award) | `401`; `404` `proposal not found` (bad or unknown id); `404` `member not found` (bad id, unknown or removed member); `403`; `409` `proposal_not_picked` |
| `DELETE /v1/proposals/{id}/attendances/{user_id}` | Admin | `204` (also when not confirmed) | `401`; `404` `proposal not found`; `404` `member not found` (bad id only); `403` |
| `GET /v1/proposals/{id}/attendances` | Any member | `200` `{"attendances": [...]}`, ordered by `user_id`, `[]` when empty | `401`; `404` `proposal not found` |

Attendance JSON (ids as strings, like today):
`{"id","proposal_id","user_id","user_display_name","confirmed_by","confirmed_at"}`.

Profile JSON: `books_attended` (integer) replaces `meetings_attended`; every
other field unchanged.

## Testing

`go test ./...` (fakes for the stores; no test hits Postgres).

- `internal/attendance/attendance_test.go`: a non-admin caller gets
  `ErrForbidden` from Confirm and Unconfirm and the store is not called; List
  works for a non-admin.
- `internal/attendance/handler_test.go`, on the new paths:
  - confirm `200` body has `"proposal_id"` and no `"meeting_id"`
  - confirm on an unpicked proposal: `409` `proposal_not_picked`
  - unknown proposal: `404` `proposal not found` on all three routes
  - non-positive or non-numeric `{id}` / `{user_id}`: `404` with the matching message
  - member caller on PUT and DELETE: `403`
  - no token: `401`
  - un-confirm: `204`
  - list: `200`, and `[]` when empty
  - an old `/v1/meetings/...` path: unknown-path `404`
- `internal/profile/handler_test.go`: `"books_attended"` present,
  `"meetings_attended"` absent.
- Not covered by automated tests: the SQL in `store.go` and the migration
  (the repo has no database test harness). Step 2's done-when covers the
  migration by running the server against the Compose database; nobody has run
  that yet.

## Notes for the AI

- Never edit migrations `00001`-`00005`; regenerate sqlc with the Docker command
  in `AGENTS.md`, never hand-edit `*db/` output.
- Keep the confirm idempotency and the XP award/reversal logic exactly as in
  the current `store.go`; only the lock target, the column, and the status
  check change.
- The proposal lock is `FOR UPDATE`, like the meeting lock it replaces. It
  briefly serializes with votes (`FOR SHARE`) and reading finishes
  (`FOR UPDATE`) on the same proposal. That is acceptable at club scale.
- The `proposal` and `reading` packages keep their own errors; do not import
  them into `attendance`. Define `ErrProposalNotFound` and
  `ErrProposalNotPicked` in `internal/attendance`.
- `club_readings` must still work after this feature: picking, finishing, the
  reading endpoints, and the library are untouched.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":12835,"specSha256":"8968b299d975796cfd4d95061b2f1b0ad538925d902fb61328459024138fbd5d","branch":"refs/heads/feature/attendance-per-book","head":"ae54cb567d177fe1402edb7c423811f70c21d1bd","baseRef":"refs/heads/main","baseCommit":"5f472ff04099b1130fa0d542acaa0500f4922769","sourceTree":"eadd70c804c3c8ede811c4c52be000c46e47f147","landing":"local-merge","absentOptional":[]} -->

## Findings

### 24/F-23 [P3] closed - Meeting store database calls run without a deadline

**File:** internal/meeting/store.go:31
**Found:** 2026-11-27 by /audit independent (scope: current; lens: performance)
**Why it matters:** coding-standards.md (Context) says every outbound database
call has a timeout. The new `PgStore` runs `Create` (store.go:31), `Update`
(:67), `Get` (:101) and `List` (:114, :121) on the bare request context. The
two write paths hold a `FOR SHARE` lock on the reading's proposal row
(queries.sql:9, :18) until commit, so a stalled database holds a pool
connection and blocks an admin's finish of that reading (`FOR UPDATE`,
internal/reading/queries.sql:28) until the client disconnects. This is the
same drift as open findings F-04, F-11, F-13 and F-18, repeated in a fifth
package. Low impact at the project's scale; nothing is reachable without a
stalled database.
**Suggested fix:** Fix together with F-04, F-11, F-13 and F-18, preferably once
in shared middleware or the server (a request-scoped `context.WithTimeout`
with `defer cancel()`), so every store is covered. Current requirement lost:
None.
**Resolution:** Closed 2026-12-10 by /audit independent (scope: current,
Feature 24, target ae54cb5): the whole `internal/meeting` package, including
`store.go`, is deleted in this delta, with its `sqlc.yaml` entry and its
`main.go` wiring; `grep -rn -i meeting --include=*.go` finds no remaining
code. The deadline gap for the attendance store, which now locks the proposal
row instead, stays tracked in F-27.

### 24/F-24 [P3] closed - Meeting store's SQL, lock, and row mapping have no automated or recorded evidence

**File:** internal/meeting/store.go:30
**Found:** 2026-11-27 by /audit independent (scope: current; lens: tests)
**Why it matters:** The "only while the reading is in progress" rule is
enforced in `PgStore` and SQL, not in the service: the `for share of p` status
read (queries.sql:5-18), the `pgx.ErrNoRows` mapping to `ErrReadingNotFound` /
`ErrNotFound` (store.go:40, :75, :102), the status comparison (store.go:46,
:81), `ReadingExists` (store.go:114), and the `pgtype.Text` conversions
(store.go:132-152). Unit tests use a hand-written fake whose reading states
are Go constants (meeting_test.go:29-45), as the spec allows;
`go test -cover ./internal/meeting/` reports 64.8% with `store.go`
unexercised. The spec's Testing section defers the live run to `/check`, the
spec records no such run, and this review request has Check not required. The
independent reviewer did not start Docker or query a database. By inspection
no defect was found: the queries match the schema and compile under sqlc, the
generated SQL matches `queries.sql`, each write locks one proposal row before
writing, and no lock cycle exists against `Finish` (which takes `FOR UPDATE`
on the same row first and only then writes). Same gap class as F-10, F-14 and
F-19.
**Suggested fix:** No code change. Run the spec's `/check` sequence against
`docker compose up --build` (create on the current reading -> 201, edit ->
200, list, get, unknown reading -> 404, then finish the reading and see 409 on
create and edit, with `location` omitted returning `null`) and record the
result here, then close. Current requirement lost: None.
**Resolution:** Closed 2026-12-10 by /audit independent (scope: current,
Feature 24, target ae54cb5): `internal/meeting` (store, queries, handler,
tests, `meetingdb`) is deleted in this delta and migration 00006 drops the
`meetings` table, so the untested code no longer exists. No route under
`/v1/meetings` is registered (route list checked; `TestOldMeetingPathsAreGone`
asserts 404 on the old attendance paths).

### 24/F-25 [P3] closed - A retried create leaves a duplicate meeting that can never be removed

**File:** internal/meeting/handler.go:56
**Found:** 2026-11-27 by /audit independent (scope: current; lens: quality)
**Why it matters:** coding-standards.md (HTTP API) says writes a client may
retry must be idempotent. `POST /v1/readings/{id}/meetings` has no natural key
and no `Idempotency-Key`, so a double submit or a retry after a lost response
creates a second identical row (store.go:49; asserted by `TestCreateRoute`,
handler_test.go:91). The spec states this on purpose and `openapi.yaml`
documents it, so the code matches its contract. The consequence is larger
here than for other creates because the same spec has no delete: the
duplicate stays in every list of that reading permanently, can only be edited
into something else while the reading is in progress, and Attendance
(feature 10) will be able to point at it. Low impact: only admins can create
meetings, in one small club.
**Suggested fix:** A user decision, not an automatic repair. Either accept it
(record the reason here), or decide a rule before feature 10 builds on these
rows: for example an admin-only delete for a meeting with no attendance, or
answering the existing meeting when the same reading already has one with the
same `scheduled_at`. The second option changes shipped behavior ("two
identical calls create two"). Current requirement lost: None for accepting or
adding delete.
**Resolution:** Re-examined 2026-11-27 by /audit independent (scope: current,
Feature 10, target f721180): still open; no user decision is recorded.
Feature 10 now builds on these rows as its spec states (Open question 4):
`PUT /v1/meetings/{id}/attendances/{user_id}` works on any existing meeting,
so a member confirmed on both copies of a duplicated meeting holds two
attendances and two 10 XP awards (internal/attendance/store.go:49-62). An
admin can undo one with `DELETE`, which reverses its award.
Closed 2026-12-10 by /audit independent (scope: current, Feature 24, target
ae54cb5): meeting creation is removed with `internal/meeting` and the
`meetings` table (migration 00006). Attendance is now unique per
`(proposal_id, user_id)` (`attendances_one_per_member`), so the duplicate
attendance and double award this entry describes can no longer arise.

### 24/F-54 [P3] closed - schema.md still records that comments and ratings are allowed on any book

**File:** blueprint/reference/schema.md:227
**Found:** 2026-12-09 by /audit (scope: current; lens: quality)
**Why it matters:** Under "Decisions on record", schema.md says "Comments and
ratings attach to the book, and are allowed on any book." Feature 22 reverses
that decision: a new rating or comment needs a book the club is reading or
has read (`ErrBookNotRead`, 409 `book_not_read`). The code, `openapi.yaml`,
the package docs and the overview now agree with each other, but the schema
reference contradicts them, and a later feature that reads its decisions will
plan against the old rule.
**Suggested fix:** Change the line to say comments and ratings attach to the
book, and new ones are allowed only once one of its proposals is
`currently_reading` or `already_read`; existing ones stay, and comments stay
editable and deletable. Current requirement lost: None.
**Resolution:** Re-examined 2026-12-09 by /audit independent (scope: current,
Feature 23, target e8c13dc): still open; P3 stands. Feature 23 edits the
next decision line (schema.md:228-229, now "books rated") but leaves
schema.md:227 unchanged, as its spec's Out of scope states.
Fixed 2026-12-09 by /implement (fix/stale-review-rule-in-schema-md): the
bullet at schema.md:227 now states the Feature 22 rule (new comments and
ratings only once a proposal of the book is `currently_reading` or
`already_read`; existing ones stay, comments stay editable and deletable, an
existing rating on such a book cannot be changed). Awaiting /audit re-review.
Closed 2026-12-10 by /audit independent (scope: current, Feature 24, target
ae54cb5): schema.md is in this pass's reviewed set (Feature 24 edits the
neighbouring decision lines). The bullet at schema.md:223-227 states the
Feature 22 rule and matches the code: `PgStore.Rate`
(internal/rating/store.go:25-35) refuses with `ErrBookNotRead` before the
upsert, so an existing rating on a non-reviewable book cannot be changed.
Feature 24's edits to the following bullets introduce no contradiction.

## Independent review

**Status:** passed
**Target commit:** ae54cb567d177fe1402edb7c423811f70c21d1bd
**Base commit:** 5f472ff04099b1130fa0d542acaa0500f4922769
**Base ref:** main
**Spec hash:** 8968b299d975796cfd4d95061b2f1b0ad538925d902fb61328459024138fbd5d
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-12-10T18:04:38Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-10T18:10:49Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `5f472ff04099b1130fa0d542acaa0500f4922769..ae54cb567d177fe1402edb7c423811f70c21d1bd` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD` / `git merge-base main HEAD` / `sha256sum blueprint/context/current-feature.md` / `git status --porcelain`: pass (HEAD = target, merge base = base, spec hash matches, only review.md differed)
- `gofmt -l .`: pass (no files)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test ./...`: pass
- `go test -count=1 -cover ./internal/attendance/ ./internal/profile/`: pass (51.0%, 78.8%; store.go unexercised in both)
- `docker run --pull=never -v <repo>:/src:ro sqlc/sqlc:1.29.0 diff`: pass (generated code matches sources)
- `psql` read-only queries on the local Compose database: pass (goose version 5; 00006 not applied there)
- `psql` single `begin ... rollback` running migration 00006 Up, the attendance lock/exists queries and `EXPLAIN` of the insert and list, then 00006 Down: pass (database confirmed unchanged afterwards)
- `/check`: not run (not required by the request)
- `go test -race ./...`: unavailable (no cgo on this machine, per AGENTS.md)

### Evidence

- Full delta reviewed: 44 files (migration 00006, `internal/attendance`, `internal/profile`, deleted `internal/meeting`, regenerated `*db/models.go`, `main.go`, `sqlc.yaml`, `openapi.yaml`, `blueprint/reference/schema.{md,sql}`, plan and overview docs).
- Admin rule stays in the service before any store call (`TestWritesRequireAdmin`); list is open to any member as specified; all three routes are wrapped in `requireAuth`.
- Registered route list across all handlers has no pattern conflict; no `/v1/meetings` route remains; `grep -i meeting` in Go code finds only the migration, the old-path test, and one stale doc comment (F-59).
- Proposal status only moves forward (only `reading` queries update it, to `currently_reading` then `already_read`), so the status read under `FOR UPDATE` is sufficient for the picked rule.
- Migration 00006 Up produced exactly the `attendances` table in `schema.sql`; `on conflict (proposal_id, user_id)` infers `attendances_one_per_member`; Down restored the original constraint name and `meetings`.
- `openapi.yaml` documents the new paths, `409 proposal_not_picked`, `proposal_id`, and `books_attended`; error mapping in `handler.go` matches.

### Findings

- New: F-56 [P3], F-57 [P3], F-58 [P3], F-59 [P3] (all open, non-blocking)
- Closed: F-23, F-24, F-25 (meeting code removed), F-54 (schema.md rule re-reviewed)
- Re-examined, unchanged status: F-26 [P2] open, F-27 [P3] open, F-28 [P3] unverified
- No P0 or P1 finding is open or fixed

### Remaining risk

- `PgStore` for attendance (transactions, award and reversal writes, `pgx.ErrNoRows` branches) and the HTTP routes have never run against a database (F-26).
- Goose has not applied migration 00006 on any recorded database and the server has not been started on the migrated schema (F-56).
- `/check` was not run (not required); no API server was started by this review.
- `go test -race ./...` unavailable locally (no cgo).

## Try it now

Start the API the usual way (`go run .` with the env vars from `AGENTS.md`).
The startup log should report `migrations applied` with version `6`. Then:

1. Meetings are gone: `curl -i http://localhost:8080/v1/meetings/1/attendances`
   answers `404` with `{"code":"not_found","message":"not found"}`.
2. The new route exists: `curl -i http://localhost:8080/v1/proposals/1/attendances`
   without a token answers `401` `unauthenticated`.
