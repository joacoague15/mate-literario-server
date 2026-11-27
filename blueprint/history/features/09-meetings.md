# Feature: Meetings

**From build-plan:** feature 9
**Build attempt:** 1
**Branch:** feature/meetings
**Status:** verified

## Goal

Admins can create and edit meetings (date, time, and place) for the book the
club is reading now. Any signed-in member can read a meeting and list a
reading's meetings, so a UI can show them and so Attendance (feature 10) has
meetings to point at.

## In scope

- A new package `internal/meeting` (service, store, handler, sqlc queries),
  wired in `main.go`.
- Four endpoints:
  - `POST /v1/readings/{id}/meetings` - admin creates a meeting.
  - `PUT /v1/meetings/{id}` - admin edits a meeting (full replacement).
  - `GET /v1/meetings/{id}` - any member views a meeting.
  - `GET /v1/readings/{id}/meetings` - any member lists a reading's meetings.
- `openapi.yaml` entries for the four endpoints and their schemas.
- Unit tests for the rules and the HTTP contract.

## Out of scope

- Attendance, XP for attendance, and anything on the `attendances` table
  (feature 10).
- Deleting or cancelling a meeting. The plan says "create and edit" only.
- Reminders (deferred in the plan), recurring meetings, time zones stored per
  meeting, and any link between a meeting's time and the reading's
  `starts_on` / `ends_on`.
- A migration. The `meetings` table and `meetings_reading_idx` already exist
  in `00001_initial_schema.sql`.
- Pagination of the meeting list. A reading has a handful of meetings and
  only admins can add them.
- Changes to existing endpoints, including adding meetings to
  `GET /v1/library` or `GET /v1/readings/{id}`.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **Queries and generated code.** Add `internal/meeting/queries.sql`
  and a matching `sqlc.yaml` block (package `meetingdb`, out
  `internal/meeting/meetingdb`, same options as the other blocks). Queries:
  - `LockReadingStatus :one` - the status of reading `$1`'s proposal,
    `for share of p` (join `club_readings r` to `proposals p`). No row means
    the reading does not exist.
  - `LockMeetingReadingStatus :one` - the same status reached from meeting
    `$1` (join `meetings m` to `club_readings r` to `proposals p`),
    `for share of p`. No row means the meeting does not exist.
  - `CreateMeeting :one` - insert `club_reading_id`, `scheduled_at`,
    `location` (nullable), `created_by`; return every column.
  - `UpdateMeeting :one` - set `scheduled_at` and `location` for id `$1`;
    return every column.
  - `GetMeeting :one` - every column by id.
  - `ReadingExists :one` - `select exists (...)` on `club_readings`.
  - `ListMeetingsByReading :many` - every column for a reading,
    `order by scheduled_at, id`.

  Generate with the sqlc Docker command from `AGENTS.md`.
  **Done when:** `sqlc generate` exits 0, `internal/meeting/meetingdb/` exists
  with the seven queries, no other generated file changed, and
  `go build ./...` passes.

- [x] 2. **Service and store.** Add `internal/meeting/meeting.go` (package
  doc, `Meeting`, errors, `ValidationError`, `Store` interface, `Service` with
  `Create`, `Update`, `Get`, `List`) and `internal/meeting/store.go`
  (`PgStore`). The service checks `caller.IsAdmin` first for `Create` and
  `Update` (`ErrForbidden`), then validates input as written under Data /
  contracts, then calls the store. The store runs `Create` and `Update` in one
  transaction each: lock the status with the `for share` query, return
  `ErrReadingNotFound` / `ErrNotFound` on no row, return `ErrReadingFinished`
  when the status is not `currently_reading`, otherwise write and commit.
  `List` returns `ErrReadingNotFound` when `ReadingExists` is false. Add
  `meeting_test.go` with a fake store covering: non-admin create and update
  are refused before validation and before the store; `scheduled_at` missing,
  not RFC 3339, without an offset, and year 0; a valid `scheduled_at` with an
  offset reaches the store as the same instant; location missing, null, blank,
  trimmed, exactly 200 runes, 201 runes, and containing NUL; store errors
  (`ErrNotFound`, `ErrReadingNotFound`, `ErrReadingFinished`, an unexpected
  error) pass through wrapped so `errors.Is` still matches.
  **Done when:** `go test ./internal/meeting/` passes and `go vet ./...` is
  clean.

- [x] 3. **Handler, wiring, and API reference.** Add
  `internal/meeting/handler.go` with `NewHandler(svc, logger, requireAuth)`
  and `Register` adding the four routes behind `requireAuth`, following
  `internal/reading/handler.go` (identity check, `pathID`, `api.DecodeJSON`,
  `writeServiceError`, `internalError` with the request id). Wire it in
  `main.go`. Add the paths, a `MeetingID` parameter, `MeetingNotFound` and
  `ReadingFinished` responses, and `MeetingRequest`, `Meeting`, and
  `MeetingList` schemas to `openapi.yaml`. Add `handler_test.go` covering, per
  route: the success status and the exact JSON field set (location as a string
  and as `null`; an empty list is `"meetings": []`); 400 `invalid_json`
  (unknown field, not JSON, empty body) on the two write routes; 403 for a
  non-admin on the two write routes and 200 for a non-admin on the two read
  routes; 404 for unknown and malformed ids (`0`, `-1`, `abc`) with the right
  message; 409 `reading_finished`; 422 `validation_failed`; 500 `internal`
  with no error detail; a missing identity gives 500 without calling the
  store.
  **Done when:** `gofmt -l .` prints nothing, `go vet ./...` is clean, and
  `go test ./...` passes.

## Files / areas

- `internal/meeting/queries.sql` (new)
- `internal/meeting/meetingdb/` (new, generated; never hand-edited)
- `internal/meeting/meeting.go`, `store.go`, `handler.go` (new)
- `internal/meeting/meeting_test.go`, `handler_test.go` (new)
- `sqlc.yaml` (new block)
- `main.go` (construct and register the handler)
- `openapi.yaml` (new paths, parameter, responses, schemas)

Read for patterns, do not change: `internal/reading/reading.go`, `store.go`,
`handler.go`, and their tests (admin check, transactions, error mapping,
fake store); `internal/proposal/store.go` `setVote` (the `for share` status
check); `internal/book/book.go` (text field validation).

## Data / contracts

No schema change. Table `meetings`: `id`, `club_reading_id`, `scheduled_at`
(timestamptz, not null), `location` (text, nullable), `created_by`,
`created_at`. Rows are never deleted by this feature.

**Meeting (response body of all four routes; the list wraps it):**

```json
{
  "id": "4",
  "reading_id": "2",
  "scheduled_at": "2026-12-10T22:00:00Z",
  "location": "Café Tortoni",
  "created_by": "1",
  "created_at": "2026-11-27T18:00:00Z"
}
```

- Ids are JSON strings. `reading_id` is the `club_reading_id` column.
- `scheduled_at` and `created_at` are RFC 3339 in UTC, like every timestamp in
  the API. The offset the admin sent is not stored; the instant is.
- `location` is a string or `null`, never omitted. It is admin-entered plain
  text; the OpenAPI description says a UI must render it as text, never HTML.
- `created_by` is the admin who created the meeting; an edit does not change
  it. There is no "edited" field (the table has none).

**MeetingRequest (body of `POST` and `PUT`, same rules for both):**

| Field | Rule |
|---|---|
| `scheduled_at` | Required string. RFC 3339 with an offset or `Z` (`time.RFC3339`), year 1 or later. Else 422, message `scheduled_at must be an RFC 3339 date-time with an offset`. Past times are allowed. |
| `location` | Optional. Surrounding spaces trimmed. Missing, `null`, empty, or whitespace-only means no location (stored as NULL). At most 200 characters (runes) after trimming, else 422 `location must be at most 200 characters`. No NUL, else 422 `location must not contain NUL characters`. |

Unknown fields, a wrong JSON type, an empty body, or trailing data: 400
`invalid_json` (existing `api.DecodeJSON` behaviour). `PUT` replaces both
fields: omitting `location` clears it.

**Routes:**

| Route | Who | Success | Errors |
|---|---|---|---|
| `POST /v1/readings/{id}/meetings` | Admin | 201, the new meeting. Each call creates a meeting; two identical calls create two. | 400, 401, 403, 404 `reading not found`, 409 `reading_finished`, 422, 500 |
| `PUT /v1/meetings/{id}` | Admin | 200, the meeting after the edit. Repeating the same edit is safe. | 400, 401, 403, 404 `meeting not found`, 409 `reading_finished`, 422, 500 |
| `GET /v1/meetings/{id}` | Member | 200, the meeting, whether its reading is current or finished. | 401, 404 `meeting not found`, 500 |
| `GET /v1/readings/{id}/meetings` | Member | 200, `{"meetings": [...]}`, ordered by `scheduled_at` then id; `[]` when the reading has none. Works for current and finished readings. | 401, 404 `reading not found`, 500 |

- **Authorization:** the caller comes only from the `account.Identity` that
  `requireAuth` puts in the context. Admin means `Identity.IsAdmin`. A
  non-admin on a write route gets 403 `forbidden`, message
  `admin access required`, like the reading routes.
- **Order of answers on write routes:** 401, then 400 (body), then 403, then
  422, then 404 / 409. This matches `POST /v1/readings`.
- **"For the current book":** create and edit are allowed only while the
  meeting's reading has status `currently_reading`. Otherwise 409, code
  `reading_finished`, message `the reading is already finished`.
- **Malformed path ids** (not a positive int64) answer the route's 404.
- **Concurrency:** the status read uses `for share` on the proposal row inside
  the write's transaction. Finishing a reading locks that row `for update`, so
  a meeting is never created or edited after the finish commits. Two edits of
  the same meeting: the last one wins.
- **Errors:** 500 `internal` with the generic message; the real error is
  logged with the request id.

## Testing

- Verify command (observed passing on `master` before this spec: `gofmt -l .`
  empty, `go vet ./...` clean, `go test ./...` all ok):
  `gofmt -l .`, `go vet ./...`, `go test ./...`.
- New unit tests as listed in steps 2 and 3, using a fake `Store`.
- The SQL, the transactions, and the lock are checked only by sqlc compiling
  the queries; the repository has no database-backed tests. `/check` should
  try the four routes against `docker compose up --build` (create on the
  current reading, edit, list, then finish the reading and see 409 on create
  and edit) and report what was actually run.
- No browser tests: there is no UI.

## Notes for the AI

- Read the HTTP API, Database, Errors, and Testing sections of
  `blueprint/context/coding-standards.md` before writing code.
- `internal/meeting` must not import `internal/reading`, `internal/proposal`,
  or `internal/book`. It reads reading status through its own queries.
- Parse `scheduled_at` with `time.Parse(time.RFC3339, ...)`. No clock is
  read, so no time seam is needed.
- Request fields are `*string` so a missing `scheduled_at` is a 422, not a
  zero time.
- Do not add delete, pagination, an `updated_at` column, a migration, or a
  shared validation helper across packages.
- The 200-character location cap is a product limit only (the column is
  unindexed `text`); it can change without a migration.
- Update `openapi.yaml` in the same change as the handler.

## Open questions

Each has a default written into the spec above. Change them at review if a
default is wrong; none blocks implementation.

1. **Meetings freeze when the reading is finished.** The plan says meetings
   are "for the current book", so create and edit return 409 once the reading
   is `already_read`. Consequence: if the club's last meeting happens after an
   admin marks the book as read, it cannot be added or corrected. The
   alternative is to allow create and edit on any reading.
2. **No delete.** A meeting created by mistake can only be edited. The plan
   lists "create and edit" only. Adding delete later interacts with
   attendance and XP (feature 10).
3. **Member read routes.** The plan names only the admin actions. The two
   `GET` routes are included because a UI and feature 10 need to find
   meetings; they expose only date, place, and the creating admin's id.
4. **Limits.** Location is capped at 200 characters, and past
   `scheduled_at` values are accepted (so an admin can record a meeting that
   already happened). Neither is stated in the plan.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":12532,"specSha256":"735f010a293a6916db8cfa49cad395de95a441cdf46cc476beeb64ee9382202b","branch":"refs/heads/feature/meetings","head":"9d4472a762294b37ddaa70ebe131235151f08c0e","baseRef":"refs/heads/master","baseCommit":"57430a867e09471ebf222ab184908f273bd03b61","sourceTree":"98d4a85d24ce9bf4cc958c6401f65c05063b82b2","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 9d4472a762294b37ddaa70ebe131235151f08c0e
**Base commit:** 57430a867e09471ebf222ab184908f273bd03b61
**Base ref:** master
**Spec hash:** 735f010a293a6916db8cfa49cad395de95a441cdf46cc476beeb64ee9382202b
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-11-27T13:58:48Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-27T14:00:49Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `57430a867e09471ebf222ab184908f273bd03b61..9d4472a762294b37ddaa70ebe131235151f08c0e` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`, `git merge-base master HEAD`, `git status --porcelain --untracked-files=all`, `sha256sum blueprint/context/current-feature.md`: pass (HEAD, merge base, and spec hash match the request; only `blueprint/context/review.md` differed before the review)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test ./...`: pass
- `go test -count=1 ./...`: pass (uncached; `internal/meeting` ok)
- `go test -cover ./internal/meeting/`: pass (64.8% of statements; `store.go` is not exercised)
- `sqlc generate` (Docker): unavailable (not run; the reviewer may write only the two evidence files)
- `go test -race ./...`: unavailable (needs cgo; `CGO_ENABLED=0` on this machine per AGENTS.md)
- `/check` live run against Docker Compose: unavailable (not required by the request; not run)
- Blueprint run-state helper (`run-state.mjs`): unavailable (not run; it writes `blueprint/.state/run.json`, outside the reviewer's two permitted files)

### Evidence

- Reviewed the whole `57430a8..9d4472a` delta: `internal/meeting/` (`meeting.go`, `store.go`, `handler.go`, `queries.sql`, both test files, generated `meetingdb/`), `main.go`, `sqlc.yaml`, `openapi.yaml`, and the spec.
- Authorization: all four routes sit behind `requireAuth` (handler.go:30-33); `Create` and `Update` check `caller.IsAdmin` before validation and the store (meeting.go:86, :103); `created_by` comes from the identity, never the body; unknown body fields are rejected.
- Input: body capped by `api.DecodeJSON`; `scheduled_at` parsed with `time.RFC3339` and bounded to years 1-9999 in UTC; location trimmed, capped at 200 runes, NUL rejected; all SQL is parameterized.
- Concurrency by inspection: the write paths take `FOR SHARE OF p` on the proposal row (queries.sql:9, :18); `reading.Finish` takes `FOR UPDATE OF p` on the same row before any write (internal/reading/queries.sql:28, store.go:166), so no lock cycle and no meeting write after a finish commits.
- Routes: the four new `ServeMux` patterns do not conflict with any existing registered pattern; `meetings_reading_idx (club_reading_id, scheduled_at)` serves the list query.
- Tests: no skipped, focused, or placeholder tests in `internal/meeting`; handler tests assert exact JSON bodies, statuses, codes, and that refused requests never reach the store.
- The generated `meetingdb/queries.sql.go` SQL text matches `queries.sql` by reading; no other generated package changed in the delta.

### Findings

- F-23 [P3] open - Meeting store database calls run without a deadline
- F-24 [P3] open - Meeting store's SQL, lock, and row mapping have no automated or recorded evidence
- F-25 [P3] open - A retried create leaves a duplicate meeting that can never be removed

### Remaining risk

- `PgStore` (the SQL, the transactions, the share lock, the no-row mappings) was reviewed by inspection only; no request was run against a database by the reviewer, and the spec records no live run (F-24).
- `/check` live run: unavailable; not required and not run.
- `sqlc generate`: unavailable; generated code was compared to `queries.sql` by reading, not by regenerating.
- `go test -race ./...`: unavailable on this machine (no cgo).
- Blueprint run-state helper: not run, so the dashboard shows no activity for this review.
- `GET /v1/readings/{id}/meetings` is not paginated, by the spec's explicit decision; it is bounded only by how many meetings admins create.
- Reviewer adapter, model, and fresh context are declared metadata, not proof.

## Try it now

Run or do:

Rebuild the stack so the API includes the new routes (you run this): `docker compose up --build -d`. Then, in PowerShell, with a session token from `POST /v1/sessions`:

```powershell
curl.exe -s -H "Authorization: Bearer <token>" "http://localhost:8080/v1/readings/1/meetings"
```

Expected:

```json
{"meetings":[]}
```

This proves:

The meeting routes are registered behind auth, and a member can list the meetings of an existing reading, which has none yet.
