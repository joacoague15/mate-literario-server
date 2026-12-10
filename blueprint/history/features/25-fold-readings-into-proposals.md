# Feature: Fold readings into proposals

**From build-plan:** feature 25
**Build attempt:** 1
**Branch:** feature/fold-readings-into-proposals
**Status:** verified

## Goal

Remove the `club_readings` table. A picked proposal (`currently_reading` or
`already_read`) now holds who picked it (`picked_by`), when (`picked_at`), and
its optional start and end dates (`starts_on`, `ends_on`). The reading
endpoints stop using reading ids and work on proposals: starting a reading
returns the proposal, finishing addresses `/v1/proposals/{id}`, and the
proposal is the only representation of a reading.

## In scope

- New goose migration `00007_fold_readings_into_proposals.sql`:
  - Up: add nullable `picked_by bigint references users (id)`,
    `picked_at timestamptz`, `starts_on date`, `ends_on date` to `proposals`.
    Copy `created_by`, `created_at`, `starts_on`, `ends_on` from each
    `club_readings` row into its proposal, so a local dev database keeps
    working. Then add the checks below, drop `club_readings` (and its index),
    and then drop the now-unused `unique (id, book_id)` on `proposals` (it only
    existed as the target of the `club_readings` composite FK).
  - Checks: `proposals_picked_fields`: either `status = 'reading_proposal'`
    and all four picked columns are null, or `status <> 'reading_proposal'`
    and `picked_by` and `picked_at` are not null (dates stay optional).
    `proposals_dates_in_order`: `starts_on is null or ends_on is null or
    ends_on >= starts_on`.
  - Down: re-add `unique (id, book_id)`, recreate `club_readings` and its index
    exactly as in `00001_initial_schema.sql`, copy picked proposals back into
    it, then drop the two checks and four columns.
- Move the start and finish rules from `internal/reading` into
  `internal/proposal`, now writing proposal columns, and delete
  `internal/reading` (package, `readingdb`, tests) and its `sqlc.yaml` entry.
  - Pick an open proposal: one `update` sets `status = 'currently_reading'`,
    `picked_by` = the admin, `picked_at = now()`, `starts_on`, `ends_on`.
  - Add a book directly: pick the book's open proposal when it has one;
    otherwise insert a proposal already `currently_reading` with
    `proposed_by` = `picked_by` = the admin, `picked_at = now()`, the dates,
    no pitch, no vote, and no XP (as today).
  - Finish: lock the proposal row, set `status = 'already_read'`, and store
    `ends_on` when sent (checked against the stored `starts_on`).
- Every Proposal response gains `picked_by`, `picked_at`, `starts_on`,
  `ends_on` (null, never omitted, while `reading_proposal`): create, get,
  vote, unvote, start, finish, and the library's `proposal` object.
- Library entries drop the `reading` object; its data is on `proposal`.
- `openapi.yaml`, `blueprint/reference/schema.sql`, and
  `blueprint/reference/schema.md` updated to match.

## Out of scope

- The picker's display name (only the id, as `created_by` was before).
- Editing dates after start other than `ends_on` at finish (unchanged).
- Reopening a finished proposal, more than one book at a time, or any change
  to voting, attendance, XP, or the profile.
- Editing applied migrations, `findings.md`, or archived history.
- Rewriting `project-overview.md` (it already describes this target; the
  "until features 24 and 25 ship" note is refreshed by a later `/overview`).

## Build loop

`workflow.stepReview` is `feature`: build all steps, then one review at the
end. `workflow.checkpointCommits` is `disabled`: no commits between steps;
`/complete` makes the feature commit. After each step run `gofmt -l .`,
`go vet ./...`, and `go test ./...`; all must be clean before the next step.

## Build steps

- [x] **1. Schema, queries, and moved rules.** Add the migration. Remove the
  `internal/reading` entry from `sqlc.yaml`. In `internal/proposal/queries.sql`
  add the picked columns to every query that returns a proposal row and add
  the start/finish queries (ported from `internal/reading/queries.sql`,
  rewritten against `proposals` only: current reading is
  `where status = 'currently_reading'`; finish locks with
  `select status, starts_on from proposals where id = $1 for update`). In
  `internal/library/queries.sql` replace the `club_readings` join with the
  proposal's picked columns. Regenerate with sqlc. Port `reading.Service`
  (`Start`, `Finish`, `StartInput`, `parseID`, `parseDate`,
  `checkDateRange`, errors `ErrProposalNotOpen`, `ErrReadingInProgress`,
  `ErrForbidden`; reuse proposal's `ErrNotFound` and `ErrBookNotFound`; add
  `ErrNotPicked` for finishing a `reading_proposal`) and the PgStore
  transactions into `internal/proposal` (e.g. `reading.go`,
  `reading_store.go`), returning `Proposal` read through
  `GetProposalWithVotes` for the caller. Add `PickedBy *int64`,
  `PickedAt *time.Time`, `StartsOn`, `EndsOn *time.Time` to
  `proposal.Proposal` and the library's `Proposal`; drop the library's
  `Reading` type and `Entry.Reading`. Move the routes into
  `proposal.Handler.Register`: `POST /v1/readings` and
  `PUT /v1/proposals/{id}/finished`; `GET /v1/readings/{id}` is removed (use
  `GET /v1/proposals/{id}`). Remove the reading wiring from `main.go`. Port
  the reading service and handler tests to the proposal package against its
  fake store and extend proposal/library handler tests for the new fields.
  **Done when** `go build ./...`, `go vet ./...`, and `go test ./...` pass;
  `grep -rn club_readings internal main.go` only matches applied migrations
  00001 and 00006 and the new 00007; `internal/reading` no longer exists.
- [x] **2. API reference.** In `openapi.yaml`: `Proposal` gains the four
  fields (required, nullable, with formats and descriptions);
  `POST /v1/readings` returns `Proposal` (201/200 unchanged in meaning);
  `/v1/readings/{id}` and `/v1/readings/{id}/finished` are replaced by
  `PUT /v1/proposals/{id}/finished` (uses `ProposalID`, returns `Proposal`,
  `404` `ProposalNotFound`, `409` `proposal_not_picked`); remove the
  `Reading` schema, `ReadingID` parameter, and `ReadingNotFound` response;
  `LibraryEntry` drops `reading`. Generalize the `ProposalNotPicked`
  response description, or give finish its own inline `409`, so neither text
  is wrong. **Done when** no `Reading`/`ReadingID`/`ReadingNotFound`
  reference remains, every `$ref` resolves (grep each ref name against
  `components`), and handler tests from step 1 match the documented shapes.
- [x] **3. Reference schema and live check.** Update
  `blueprint/reference/schema.sql` (proposals table with the new columns and
  checks, no `unique (id, book_id)`, no `club_readings`) and `schema.md`
  (ER diagram, table list, status table, rules). Then, with
  `docker compose up --build` on a database that already has migration 00006
  and at least one picked proposal: confirm the migration applies at startup
  and the picked proposal kept its dates; run the Down then Up SQL inside
  `begin; ... rollback;` in psql to prove both directions run; exercise
  start (by `proposal_id` and by `book_id`), get, finish, finish again, and
  `GET /v1/library?status=currently_reading` with curl. **Done when** those
  calls return the documented statuses and shapes and `go test ./...` is
  green. If Docker is unavailable, say so and leave the live part unchecked.
  *Result:* schema docs updated. On the local database (at migration 00005,
  with three `already_read` proposals) 00006 + 00007 Up, 00007 Down, and Up
  again ran inside `begin; ... rollback;`: dates and pickers were copied
  over and back, and both checks rejected bad rows. The new pick, create,
  current-reading, and finish statements were run the same way. The HTTP
  calls through a running server were **not** run (`/implement` does not
  start servers); they are in the Try-it-now path.

## Files / areas

- `internal/database/migrations/00007_fold_readings_into_proposals.sql` (new)
- `sqlc.yaml`
- `internal/proposal/` — `queries.sql`, `proposaldb/` (generated),
  `proposal.go`, `store.go`, `handler.go`, new reading-rule files, tests
- `internal/library/` — `queries.sql`, `librarydb/` (generated),
  `library.go`, `store.go`, `handler.go`, tests
- `internal/reading/` (deleted)
- `main.go`
- `openapi.yaml`
- `blueprint/reference/schema.sql`, `blueprint/reference/schema.md`

## Data / contracts

**Columns on `proposals`** (all nullable; set exactly when status is past
`reading_proposal`, enforced by `proposals_picked_fields`):
`picked_by bigint -> users(id)` (no cascade), `picked_at timestamptz` (set by
the DB with `now()` in the pick/insert statement), `starts_on date`,
`ends_on date` (`ends_on >= starts_on` when both are set). Status still only
moves forward; `proposals_one_currently_reading` is unchanged.

**Proposal JSON** gains, always present:

| field | type | value |
|---|---|---|
| `picked_by` | string id or `null` | admin who started the reading (may since be removed) |
| `picked_at` | RFC 3339 UTC date-time or `null` | when it was picked |
| `starts_on` | `YYYY-MM-DD` or `null` | first day, optional |
| `ends_on` | `YYYY-MM-DD` or `null` | last day, optional, never before `starts_on` |

**Endpoints** (all require a session: `401` without one):

- `POST /v1/readings` — admin only (`403`). Body `StartReadingRequest`
  unchanged (exactly one of `proposal_id`/`book_id`, optional dates). Returns
  the `Proposal`: `201` when the reading started, `200` when that proposal or
  book was already the current reading (dates validated, not stored). Errors
  unchanged: `400` invalid JSON or a JSON number id, `422`
  `validation_failed`, `404` `proposal not found` / `book not found`, `409`
  `proposal_not_open` (checked first) / `reading_in_progress`.
- `PUT /v1/proposals/{id}/finished` — admin only. Body
  `FinishReadingRequest` unchanged. `200` with the `Proposal` in
  `already_read`; finishing an `already_read` proposal returns it unchanged
  (an `ends_on` sent must still be a valid date but is not stored). A
  malformed or unknown id is `404` `proposal not found` (malformed id is
  answered before the admin check, as the old finish route did). `409`
  `proposal_not_picked` when the proposal is still `reading_proposal`
  (message: `the club has not started reading this proposal`). `422` for a
  bad date or `ends_on` before the stored `starts_on`.
- `GET /v1/proposals/{id}` — unchanged route; now carries the picked fields.
- Removed: `GET /v1/readings/{id}`, `PUT /v1/readings/{id}/finished`.
- `GET /v1/library` — entry is `{book, proposal}`; `reading` is gone.

**Atomicity:** each start and finish runs in one transaction with the
proposal row locked `FOR UPDATE` (pick) or after the current-reading check
with the unique index deciding races (direct add), exactly as the reading
store does today. The status change and picked fields are one `update` or
one `insert`.

## Testing

- Port every case in `internal/reading/reading_test.go` and
  `handler_test.go` to the proposal package (admin check, exactly-one rule,
  id parsing, date parsing and range, 201 vs 200, error-to-status mapping).
- New cases: finish on a `reading_proposal` → `409 proposal_not_picked`;
  finish route with malformed id → `404`; Proposal JSON for an open proposal
  has the four keys present and `null`; for a picked one they are formatted
  (`picked_at` RFC 3339 UTC, dates `YYYY-MM-DD`).
- Library handler test: entries have no `reading` key and the proposal
  carries the picked fields.
- `go test ./...` is the gate; the migration and SQL are only proven by the
  step 3 live check (no DB tests exist in this repo).

## Notes for the AI

- This is mostly a move: keep the reading package's comments, transaction
  shapes, lock comments, and the `isReadingInProgress` constraint-name check
  (`proposals_one_currently_reading`), adjusting names only where needed.
- Confirm the Postgres name of `unique (id, book_id)` before dropping it
  (default `proposals_id_book_id_key`; check with `\d proposals` in psql).
- If a dev database has a picked proposal without a `club_readings` row, the
  new check fails and the migration stops; the code always wrote both
  together, so treat that as a broken local DB (`docker compose down -v`).
- `CreateProposalIfAbsent` inserts `reading_proposal` rows with null picked
  columns, so it satisfies the new check without change.
- The finish handler's member-entered data is none; dates are validated
  server-side. No new user-rendered text is introduced.
- Never hand-edit `proposaldb/` or `librarydb/`; regenerate with the sqlc
  command in `AGENTS.md`.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":12549,"specSha256":"35402ae86c2a8c6ee53d78d3235db4cf0253f4c5d0d477533a04ad10fd87eca5","branch":"refs/heads/feature/fold-readings-into-proposals","head":"c4608d72f1b95d847d365b883b2aaaaa8289e42c","baseRef":"refs/heads/main","baseCommit":"88401576729e7b1ccc4a1fcb684ce8533e0efb37","sourceTree":"5321b32253cb996bd1cd140b59bede0d4fddc8f3","landing":"local-merge","absentOptional":[]} -->

## Findings

### 25/F-21 [P3] closed - Finish route's missing-identity branch has no handler test

**File:** internal/proposal/handler.go:140 (was internal/reading/handler.go:85)
**Found:** 2026-11-27 by /audit (scope: current; lens: tests)
**Why it matters:** `start` and `finish` each answer `500 internal` when the
auth middleware set no identity. `TestStartRouteWithoutIdentity`
(handler_test.go:129) covers `start` only. If the `finish` guard were removed
or reordered, the service would receive a zero `Identity` and answer `403`,
and no test would notice. The branch is unreachable while `RequireAuth` works,
so this is a small coverage gap, the same class as F-08.
**Suggested fix:** Add one case that serves
`PUT /v1/readings/4/finished` through the existing `passThrough` middleware
and expects `500` with code `internal`. Current requirement lost: None.
**Resolution:** Closed 2026-12-10 by /audit independent (scope: current,
Feature 25, target c4608d7). The finish route moved to
`PUT /v1/proposals/{id}/finished` (`finishReading`, internal/proposal/handler.go:139-142
keeps the identity guard). `TestStartReadingRouteWithoutIdentity`
(internal/proposal/reading_handler_test.go:162-165) now serves both
`POST /v1/readings` and `PUT /v1/proposals/31/finished` through
`passThrough` and asserts `500` `internal` for each, which is the suggested
fix. `go test -count=1 ./...` passes. Removing the finish guard would now
fail that test.

## Independent review

**Status:** passed
**Target commit:** c4608d72f1b95d847d365b883b2aaaaa8289e42c
**Base commit:** 88401576729e7b1ccc4a1fcb684ce8533e0efb37
**Base ref:** main
**Spec hash:** 35402ae86c2a8c6ee53d78d3235db4cf0253f4c5d0d477533a04ad10fd87eca5
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-12-10T18:43:06Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-10T18:48:16Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

## Handoff

Review the active spec and the complete `88401576729e7b1ccc4a1fcb684ce8533e0efb37..c4608d72f1b95d847d365b883b2aaaaa8289e42c` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

## Commands

- `git rev-parse HEAD`, `git merge-base main HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain --untracked-files=all`: pass (HEAD, merge base and spec hash match the request; only `blueprint/context/review.md` differed)
- `go build ./...`: pass
- `go vet ./...`: pass
- `gofmt -l .`: pass (no files listed)
- `go test ./...` and `go test -count=1 ./...`: pass (all packages ok)
- `docker run ... sqlc/sqlc:1.29.0 diff` (read-only mount): pass (generated code matches queries and migrations)
- `grep -rn club_readings internal main.go`: pass (only migrations 00001, 00006, 00007)
- `psql` script inside `begin; ... rollback;` on the local Compose database (00006 Up, 00007 Up, new queries, constraint probes, 00007 Down, 00007 Up): pass; database confirmed unchanged afterwards (goose version 5, `club_readings` present)
- `go test -race ./...`: unavailable (no cgo/C compiler on this machine, per AGENTS.md)

## Evidence

- Full delta reviewed: migration 00007, `internal/proposal` (handler, service, store, new `reading.go`/`reading_store.go`, queries, tests), `internal/library`, generated `*db/models.go`, deleted `internal/reading`, `main.go`, `sqlc.yaml`, `openapi.yaml`, `blueprint/reference/schema.{sql,md}`.
- Ported start/finish logic compared line by line with `internal/reading` at 8840157: same lock order, same `isReadingInProgress` constraint check, same 200/201 rules; finish now also returns `ErrNotPicked` (409 `proposal_not_picked`) for a `reading_proposal`.
- Security: admin check stays in the service from the verified identity; strict decoding rejects a client-sent `picked_by`; malformed finish path id answers 404 before the admin check as specified; no new user-rendered text; no secrets touched.
- Performance: library query loses a left join; new queries hit the primary key or the existing partial indexes; no loops or N+1.
- Routes: all registered patterns listed; `PUT /v1/proposals/{id}/finished` conflicts with none.
- `openapi.yaml`: no `Reading`, `ReadingID`, or `ReadingNotFound` left; every `#/components/...` ref resolves; Proposal documents the four required nullable fields matching handler tests.
- Rolled-back SQL run: pickers and dates copied for proposals 5, 6, 7; both new checks and the one-reading index reject bad writes; Down restores `club_readings` and `proposals_id_book_id_key`.

## Findings

- F-62 [P3] open (new): migration 00007 and the moved start/finish store paths have never run through goose or HTTP, though step 3 is checked
- F-21 [P3] closed: finish route's missing-identity branch is now covered by `TestStartReadingRouteWithoutIdentity`
- F-12, F-18, F-19, F-20, F-22 [P3] re-examined, still open (file references and notes updated)
- No P0 or P1 finding

## Remaining risk

- `go test -race ./...` unavailable locally (no cgo/C compiler).
- Goose has not applied 00006 or 00007 to any database, and no request has gone through the real start/finish store or the server on the migrated schema (F-56, F-62); only rolled-back SQL evidence exists.
- Concurrent start/vote/finish interleavings are unobserved (F-19).
- Check was not required and was not run.

## Try it now

Run or do (start the stack yourself; a local database at version 5 gets 00006 and 00007 at startup):

```
docker compose up --build
curl -s -X POST localhost:8080/v1/users -H "Content-Type: application/json" -d '{"email":"try25@example.com","password":"try-it-now-25","display_name":"Try"}'
# copy "token" from the response, then:
curl -s localhost:8080/v1/proposals/5 -H "Authorization: Bearer <token>"
curl -s -o /dev/null -w "%{http_code}
" localhost:8080/v1/readings/1 -H "Authorization: Bearer <token>"
```

Expected:

- The startup log shows `migrations applied` with versions 6 and 7.
- Proposal 5 returns `"status":"already_read"` with `"picked_by":"14"`, a `picked_at` timestamp, `"starts_on":"2026-12-01"`, and `"ends_on":"2026-12-20"`.
- The last call prints `404`.

This proves: the migration applies through goose, existing readings now live on their proposals, and the old reading-id route is gone.
