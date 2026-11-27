# Feature: Attendance

**From build-plan:** feature 10
**Build attempt:** 1
**Branch:** feature/attendance
**Status:** verified

## Goal

Admins confirm that a member came to a meeting, and can un-confirm it. A
confirmation awards the member XP in the same transaction; un-confirming
deletes the attendance and writes a reversing XP event, so the ledger always
matches who is recorded as present. Any signed-in member can see who attended
a meeting.

## In scope

- `internal/xp`: constants for the attendance rule and a `Reverse` function
  that writes the reversing event for an award.
- A new package `internal/attendance` (service, store, handler, sqlc queries),
  wired in `main.go`.
- Three endpoints:
  - `PUT /v1/meetings/{id}/attendances/{user_id}` - admin confirms.
  - `DELETE /v1/meetings/{id}/attendances/{user_id}` - admin un-confirms.
  - `GET /v1/meetings/{id}/attendances` - any member lists who attended.
- `openapi.yaml` entries for the three endpoints and their schemas.
- Unit tests for the rules and the HTTP contract.

## Out of scope

- Showing a member's total XP, level, or meetings attended (feature 11,
  Profile). This feature only writes the ledger.
- Members marking their own attendance, RSVPs, or reminders.
- Any rule about when attendance may be confirmed: no check that the meeting
  is in the past, and no check on the reading's status.
- Deleting meetings, and any repair of finding F-25 (duplicate meetings).
- A migration. `attendances` and `xp_events` already exist in
  `00001_initial_schema.sql`.
- Pagination of the attendance list. It is bounded by the club's member count.
- Changes to existing endpoints or to how proposal XP works.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **XP: attendance rule and reversal.** In `internal/xp/xp.go` add
  `RuleAttendanceConfirmed = "attendance_confirmed"`,
  `SourceAttendance = "attendance"`, and `AttendanceConfirmedPoints = 10`
  (with the same "each row stores its own points" note as the proposal
  constant). In `internal/xp/queries.sql` add `InsertReversal :execrows`: one
  statement that inserts into `xp_events` a row copied from the award row
  matching `user_id`, `rule_key`, `source_type`, `source_id` with
  `reverses_event_id is null`, with `points = -points` and
  `reverses_event_id = <the award's id>`, `on conflict (reverses_event_id) do
  nothing`. Regenerate with the sqlc Docker command from `AGENTS.md`. Add
  `func Reverse(ctx, tx pgx.Tx, e Event) (bool, error)`: it uses `e`'s user,
  rule, and source (it ignores `e.Points`; the stored points are negated) and
  reports true when exactly one reversing row was written, false when there
  was no award or it was already reversed. Check the generated conflict target
  compiles against the `unique` constraint on `reverses_event_id`; if sqlc
  rejects it, name the constraint instead and keep the behaviour.
  **Done when:** `sqlc generate` exits 0, only `internal/xp/xpdb/` changed
  among generated files, and `go build ./...` and `go test ./internal/xp/`
  pass.

- [x] 2. **Attendance queries and generated code.** Add
  `internal/attendance/queries.sql` and a matching `sqlc.yaml` block (package
  `attendancedb`, out `internal/attendance/attendancedb`, same options as the
  other blocks). Queries:
  - `LockMeeting :one` - `select id from meetings where id = $1 for update`.
    No row means the meeting does not exist.
  - `ActiveUserExists :one` - `select exists (...)` on `users` with
    `deleted_at is null`.
  - `CreateAttendanceIfAbsent :one` - insert `meeting_id`, `user_id`,
    `confirmed_by`, `on conflict (meeting_id, user_id) do nothing`, returning
    every column. No row means it already exists.
  - `GetAttendance :one` - every column by `meeting_id` and `user_id`.
  - `DeleteAttendance :one` - delete by `meeting_id` and `user_id`,
    `returning id`. No row means there was none.
  - `MeetingExists :one` - `select exists (...)` on `meetings`.
  - `ListAttendancesByMeeting :many` - every column for a meeting,
    `order by user_id`.

  **Done when:** `sqlc generate` exits 0, `internal/attendance/attendancedb/`
  exists with the seven queries, no other generated file changed, and
  `go build ./...` passes.

- [x] 3. **Service and store.** Add `internal/attendance/attendance.go`
  (package doc, `Attendance`, errors, `Store` interface, `Service` with
  `Confirm`, `Unconfirm`, `List`) and `internal/attendance/store.go`
  (`PgStore`). The service checks `caller.IsAdmin` first for `Confirm` and
  `Unconfirm` (`ErrForbidden`) and passes `caller.UserID` as the confirming
  admin. The store runs `Confirm` and `Unconfirm` in one transaction each, as
  written under Data / contracts. Add `attendance_test.go` with a fake store
  covering: a non-admin confirm and un-confirm are refused before the store;
  confirm passes the caller's id as `confirmed_by`; confirming twice returns
  the first attendance unchanged; un-confirm of a missing attendance succeeds;
  confirm then un-confirm then confirm gives a new attendance id; store errors
  (`ErrMeetingNotFound`, `ErrMemberNotFound`, an unexpected error) pass through
  wrapped so `errors.Is` still matches.
  **Done when:** `go test ./internal/attendance/` passes and `go vet ./...` is
  clean.

- [x] 4. **Handler, wiring, and API reference.** Add
  `internal/attendance/handler.go` with `NewHandler(svc, logger, requireAuth)`
  and `Register` adding the three routes behind `requireAuth`, following
  `internal/meeting/handler.go`. Wire it in `main.go`. Add the paths, a
  `MemberIDPath` parameter for `{user_id}`, a `MemberNotFound` response, and
  `Attendance` and `AttendanceList` schemas to `openapi.yaml`. Add
  `handler_test.go` covering: `PUT` 200 with the exact JSON field set, and the
  same body when repeated; `DELETE` 204 with an empty body, also when nothing
  was confirmed; `GET` 200 for a non-admin with the list and with
  `"attendances": []`; 403 for a non-admin on `PUT` and `DELETE`; 404
  `meeting not found` for unknown and malformed meeting ids (`0`, `-1`, `abc`)
  on all three routes; 404 `member not found` for an unknown member on `PUT`
  and for a malformed `{user_id}` on `PUT` and `DELETE`; 500 `internal` with
  no error detail; a missing identity gives 500 without calling the store.
  **Done when:** `gofmt -l .` prints nothing, `go vet ./...` is clean, and
  `go test ./...` passes.

## Files / areas

- `internal/xp/xp.go`, `internal/xp/queries.sql`, `internal/xp/xpdb/`
  (generated), `internal/xp/xp_test.go`
- `internal/attendance/queries.sql` (new)
- `internal/attendance/attendancedb/` (new, generated; never hand-edited)
- `internal/attendance/attendance.go`, `store.go`, `handler.go` (new)
- `internal/attendance/attendance_test.go`, `handler_test.go` (new)
- `sqlc.yaml` (new block)
- `main.go` (construct and register the handler)
- `openapi.yaml` (new paths, parameter, response, schemas)

Read for patterns, do not change: `internal/proposal/store.go` (calling
`xp.Award` inside a transaction), `internal/meeting/` (handler, store, error
mapping, fake store and tests).

## Data / contracts

No schema change.

- `attendances`: `id`, `meeting_id`, `user_id`, `confirmed_by`,
  `confirmed_at` (set by the database), unique `(meeting_id, user_id)`. A row
  means "an admin confirmed this member attended".
- `xp_events`: append-only. An award has `reverses_event_id` null; a reversal
  has negative points and points at the award it cancels. An award can be
  reversed once (`reverses_event_id` is unique).

**Attendance (response body):**

```json
{
  "id": "42",
  "meeting_id": "4",
  "user_id": "7",
  "confirmed_by": "1",
  "confirmed_at": "2026-12-10T23:30:00Z"
}
```

Ids are JSON strings. `confirmed_at` is RFC 3339 in UTC. `confirmed_by` is the
admin who confirmed (who may since have been removed).

**Routes:**

| Route | Who | Success | Errors |
|---|---|---|---|
| `PUT /v1/meetings/{id}/attendances/{user_id}` | Admin | 200, the attendance. No request body. | 401, 403, 404 `meeting not found`, 404 `member not found`, 500 |
| `DELETE /v1/meetings/{id}/attendances/{user_id}` | Admin | 204, empty body. No request body. | 401, 403, 404 `meeting not found`, 404 `member not found` (malformed id only), 500 |
| `GET /v1/meetings/{id}/attendances` | Member | 200, `{"attendances": [...]}` ordered by `user_id`; `[]` when nobody is confirmed. | 401, 404 `meeting not found`, 500 |

**Confirm (`PUT`), one transaction:**

1. Lock the meeting row (`LockMeeting`). No row: `ErrMeetingNotFound`.
2. `ActiveUserExists` for `{user_id}`. False: `ErrMemberNotFound`. A removed
   member counts as missing, like the member routes.
3. `CreateAttendanceIfAbsent` with `confirmed_by` = the caller.
4. If a row was inserted: `xp.Award` with `UserID` = the member, `RuleKey`
   `attendance_confirmed`, `SourceType` `attendance`, `SourceID` = the new
   attendance id, `Points` 10. `Award` must report true; false is a bug (ids
   are never reused) and fails the transaction.
5. If no row was inserted: `GetAttendance` returns the existing one. Nothing
   else is written: no second award, and `confirmed_by` and `confirmed_at`
   keep their first values.
6. Commit and return the attendance.

**Un-confirm (`DELETE`), one transaction:**

1. Lock the meeting row. No row: `ErrMeetingNotFound`.
2. `DeleteAttendance`. No row: commit nothing and succeed (204). The member is
   not looked up, so an attendance of a since-removed member can still be
   un-confirmed.
3. A row was deleted: `xp.Reverse` for the member, rule
   `attendance_confirmed`, source `attendance`, the deleted attendance's id.
   `Reverse` must report true; false is a bug and fails the transaction, so
   the delete rolls back.
4. Commit.

- **Idempotency:** repeating a confirm or an un-confirm changes nothing and
  pays or reverses nothing twice. Confirming again after an un-confirm creates
  a new attendance with a new id and a new award, as `schema.md` states.
- **Concurrency:** both writes lock the meeting row first, so attendance
  changes on one meeting run one after another. The unique indexes
  (`attendances (meeting_id, user_id)`, `xp_events_one_award_per_source`,
  `reverses_event_id`) are the last line of defence.
- **Authorization:** the caller comes only from the `account.Identity` that
  `requireAuth` puts in the context; admin means `Identity.IsAdmin`. A
  non-admin on a write route gets 403 `forbidden`, message
  `admin access required`. An admin may confirm themselves.
- **Order of answers on write routes:** 401, then 404 for a malformed path id,
  then 403, then 404 for an unknown meeting or member. This matches the
  meeting and reading routes.
- **Path ids:** `{id}` not a positive int64 answers 404 `meeting not found`;
  `{user_id}` not a positive int64 answers 404 `member not found`.
- **Reading status and meeting time:** not checked. Attendance can be
  confirmed or un-confirmed for any existing meeting.
- **Errors:** 500 `internal` with the generic message; the real error is
  logged with the request id.

## Testing

- Verify command (observed passing on `master` before this spec: `gofmt -l .`
  empty, `go vet ./...` clean, `go test ./...` all ok):
  `gofmt -l .`, `go vet ./...`, `go test ./...`.
- New unit tests as listed in steps 3 and 4, using a fake `Store`. The fake
  does not model XP.
- The SQL, both transactions, the meeting lock, and the XP award and reversal
  are checked only by sqlc compiling the queries; the repository has no
  database-backed tests. This is the part of the feature that moves points, so
  `/check` should exercise it against `docker compose up --build`: confirm,
  confirm again, un-confirm, un-confirm again, confirm again, and read
  `xp_events` after each to see +10, nothing, -10 pointing at the award,
  nothing, and a new +10 for a new attendance id. Report what was actually
  run.
- No browser tests: there is no UI.

## Notes for the AI

- Read the HTTP API, Database, Errors, and Testing sections of
  `blueprint/context/coding-standards.md` before writing code.
- `internal/attendance` imports `internal/xp`, `internal/account`, and
  `internal/api` only. It must not import `internal/meeting`.
- `xp.Reverse` takes the caller's transaction, like `xp.Award`, so the
  reversal commits or rolls back with the delete.
- Do not update or delete `xp_events` rows; a trigger blocks it.
- Do not add a clock, a "meeting must be in the past" rule, pagination, bulk
  confirm, or a migration.
- The routes use two path values, `{id}` and `{user_id}`; parse both with the
  same positive-int64 rule.
- Update `openapi.yaml` in the same change as the handler.

## Open questions

Each has a default written into the spec above. Change them at review if a
default is wrong; none blocks implementation.

1. **Points: decided at spec review, 10 XP per confirmed attendance.** The
   plan does not set the number; the owner chose 10 (a proposal earns 2). The
   example in `blueprint/reference/schema.md` shows 20 and is only an
   illustration; this feature does not edit it. Each event stores its own
   points, so a later change affects only new awards.
2. **Any member can see who attended.** The plan names only the admin
   actions. The list shows user ids and the confirming admin's id, no names
   or emails. The alternative is admin-only.
3. **No timing rule.** An admin can confirm attendance for a meeting that has
   not happened yet, and for meetings of a finished reading. The second is
   needed because meetings freeze when a book is marked as read, but
   attendance is usually confirmed after the meeting.
4. **Duplicate meetings (finding F-25) stay as they are.** If an admin
   created a meeting twice, attendance can be confirmed on either copy and
   each confirmation pays XP. Deciding F-25 is separate from this feature.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":14044,"specSha256":"ebf6d18cbcaf531790dc4a1b1ab29e8f1881f875e6a955602d39c473d8bb6f84","branch":"refs/heads/feature/attendance","head":"f721180947d40e820d486b976016532674cbe0ce","baseRef":"refs/heads/master","baseCommit":"f0206d7e4216e01d749faac2cdce3c1e399b4d4d","sourceTree":"79f7d1c5bb014ac71a165c0c9355ae34dac87de4","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** f721180947d40e820d486b976016532674cbe0ce
**Base commit:** f0206d7e4216e01d749faac2cdce3c1e399b4d4d
**Base ref:** master
**Spec hash:** ebf6d18cbcaf531790dc4a1b1ab29e8f1881f875e6a955602d39c473d8bb6f84
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-11-27T14:53:01Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-27T14:56:23Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `f0206d7e4216e01d749faac2cdce3c1e399b4d4d..f721180947d40e820d486b976016532674cbe0ce` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`, `git merge-base master HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain --untracked-files=all`: pass (HEAD, merge base and spec hash match the request; only `blueprint/context/review.md` differed before the review)
- `gofmt -l .`: pass (no output)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test -count=1 ./...`: pass (10 packages ok, uncached)
- `go test -cover ./internal/attendance/ ./internal/xp/`: pass (52.2% and 20.0%; `store.go` and `Reverse` unexercised)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine, per AGENTS.md)
- `sqlc generate` followed by a diff of generated code: unavailable (it writes files outside the reviewer's two permitted paths; generated SQL was compared with `queries.sql` by reading)
- Live run of the attendance and XP transactions against PostgreSQL: unavailable (reviewer may not write to the database or rebuild containers)
- `golangci-lint run`: unavailable (not configured in this project)
- Blueprint run-state helper: unavailable (it writes `blueprint/.state/run.json`, outside the reviewer's two permitted paths)

### Evidence

- Complete `f0206d7..f721180` delta read: `internal/attendance/` (service, store, handler, queries, generated code, both test files), `internal/xp/` (xp.go, queries.sql, generated code), `main.go`, `sqlc.yaml`, `openapi.yaml`, and the spec.
- Award pairing: `CreateAttendanceIfAbsent` and `xp.Award` run in one transaction (store.go:30-82); `Award` false or any error returns before `Commit`, so the deferred rollback removes the attendance. The already-confirmed path writes nothing.
- Reversal pairing: `DeleteAttendance` and `xp.Reverse` run in one transaction (store.go:91-126); `Reverse` false or any error returns before `Commit`, so the delete rolls back. The no-attendance path writes nothing.
- Idempotency: `unique (meeting_id, user_id)`, `xp_events_one_award_per_source` and unique `reverses_event_id` (00001_initial_schema.sql:173, :222, :228) back the repeat-safe behaviour; the reversal row has a non-null `reverses_event_id`, so it is outside the partial award index.
- Lock ordering: both writes take one `FOR UPDATE` on the meeting row first and no proposal lock; `meeting.Update` takes `FOR SHARE` on the proposal and then updates the meeting, so no cycle exists between them. One possible cycle against `account.ChangeMember` through foreign-key row locks is recorded as F-28 (unverified, rolls back cleanly).
- Authorization: the admin check is in the service and uses only the `account.Identity` from `requireAuth`; non-admin writes are refused before the store (`TestWritesRequireAdmin`, `TestRoutesErrors`).
- No skipped, focused, or placeholder tests in `internal/attendance` or `internal/xp`.

### Findings

- F-26 [P2] open: attendance transactions that award and reverse XP have never been executed against a database
- F-27 [P3] open: attendance store database calls run without a deadline
- F-28 [P3] unverified: a confirm can deadlock with a concurrent admin change to the same member
- F-29 [P3] open: `Reverse`'s rows-to-reversed mapping has no unit test
- Re-examined, still open: F-15 [P3], F-25 [P3]

### Remaining risk

- No P0 or P1 finding. The verdict rests on reading the code: the SQL, both transactions, the meeting lock, and the award and reversal were not executed by the reviewer or, as far as the spec records, by anyone (F-26). Run the spec's confirm / un-confirm sequence against a local database before `/complete`.
- `go test -race ./...` unavailable on this machine.
- `sqlc generate` not re-run; generated code was checked against `queries.sql` by reading only.
- `golangci-lint run` unavailable (not configured).
- Blueprint run-state helper not run, so the dashboard shows no activity for this review.
- `openapi.yaml` was read but not validated with an OpenAPI tool. The spec's step 4 names a shared `MemberNotFound` response; the file inlines the two 404 messages per operation instead, with the same contract.
- A duplicated meeting (F-25) lets a member hold two attendances and two awards; this is the spec's stated default and awaits a user decision.
- `ActiveUserExists` takes no lock, so a member removed during a confirm can still receive the attendance and its award; the spec allows attendances of removed members and `user_xp` excludes removed users.
- An attendance row inserted outside the API (without an award) could not be un-confirmed: `Reverse` reports false and the request answers 500 by design.

## Try it now

Run or do:

Rebuild the stack so the API includes the new routes (you run this): `docker compose up --build -d`. Then, in PowerShell, with a session token from `POST /v1/sessions`:

```powershell
curl.exe -s -H "Authorization: Bearer <token>" "http://localhost:8080/v1/meetings/999/attendances"
```

Expected:

```json
{"error":{"code":"not_found","message":"meeting not found"}}
```

This proves:

The attendance list route is registered behind auth and answers an unknown meeting with the documented 404. It does not show a confirmation or any XP; the local database had no meetings when this was written.
