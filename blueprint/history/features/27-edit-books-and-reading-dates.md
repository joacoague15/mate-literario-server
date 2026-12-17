# Feature: Edit books and reading dates

**From build-plan:** feature 27
**Build attempt:** 1
**Branch:** feature/edit-books-and-reading-dates
**Status:** verified

## Goal

An admin can correct a book's title and author, and set, change, or clear the
start and end dates of a picked proposal. Today both need hand-written SQL:
a book cannot be edited, and dates can only be sent when starting or finishing
a reading.

## In scope

- `PUT /v1/books/{id}`, admin only: changes the title, the author, or both. A
  field that is not sent keeps its value. Answers `200` with the book.
- A resulting title and author that another book already has is refused with
  `409` `book_already_exists` (a new error code), and nothing changes.
- `PUT /v1/proposals/{id}/dates`, admin only, for a `currently_reading` or
  `already_read` proposal: changes `starts_on`, `ends_on`, or both. A date that
  is not sent keeps its value; an explicit `null` clears it. Answers `200` with
  the proposal.
- A body that sends neither field is `422` on both routes.
- Dates on a `reading_proposal` proposal are refused with the existing `409`
  `proposal_not_picked`.
- `openapi.yaml` documents both operations, the new code, and every sentence
  these endpoints make untrue.

## Out of scope

- The cover: it keeps `PUT` and `DELETE /v1/books/{id}/cover`. This feature
  neither reads nor changes it.
- Merging two books, or moving proposals, files, or reviews between books.
- Editing a proposal's pitch, proposer, status, `picked_by`, or `picked_at`.
- Members editing a book they added.
- A `PATCH` method: the user chose `PUT`, although a partial edit is usually a
  `PATCH`. The API has no `PATCH` route today.
- A record of who edited what.
- Any XP change, migration, or new index.
- Open findings F-63, F-64, and F-65 from feature 26.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then one review at the
end. `workflow.checkpointCommits` is `disabled`: no commits between steps;
`/complete` makes the feature commit. After each step run `gofmt -l .`,
`go vet ./...`, and `go test ./...`; all must be clean before the next step.

## Build steps

- [x] **1. Edit a book.** In `internal/book/`:
  - `queries.sql`: add `UpdateBook :one`: one `UPDATE` by `id` that sets
    `title` and `author` with `coalesce(sqlc.narg(...), <column>)`, returning
    the same columns as `SetBookCover`. Regenerate with sqlc.
  - `book.go`: add `ErrDuplicate` ("another book already has this title and
    author"), `Store.Update(ctx, id, title, author *string) (Book, error)`, and
    `Service.Update(ctx, caller, id, title, author *string) (Book, error)`; nil
    means not sent. The service refuses a non-admin first, then a call with
    neither field, then uses the existing `validateField` on each field sent.
    Update the package comment.
  - `store.go`: implement `Update`. No row is `ErrNotFound`; a `23505` on
    `books_title_author_key` is `ErrDuplicate`; anything else is wrapped.
    Correct the `FindOrCreate` comment: the conflicting row can now also be
    missing because its title or author was edited. The retry loop already
    handles that.
  - `handler.go`: register `PUT /v1/books/{id}` with a new `updateRequest` of
    two `*string` fields, reuse `coverCaller` (rename it, since it no longer
    serves only the cover), and map `ErrDuplicate` in `writeServiceError`.
  - `openapi.yaml`: add `updateBook` and the error code.

  **Done when** tests cover the cases under Testing, every `$ref` in the new
  operation resolves, and the three checks pass.
- [x] **2. Edit reading dates.** In `internal/proposal/`:
  - `queries.sql`: add `ends_on` to `GetProposalForUpdate`, and add
    `SetProposalDates :exec` (set both date columns by `id`). Regenerate with
    sqlc.
  - `reading.go`: add a small type for one date edit that tells "not sent",
    "clear", and a value apart, used for the raw request value and for the
    parsed date. Add `Service.SetDates(ctx, caller, id, startsOn, endsOn)`. It
    refuses a non-admin first, then a call with neither date, then uses the
    existing `parseDate` on each date sent, and `checkDateRange` when both are.
  - `proposal.go`: add `Store.SetDates(ctx, id, callerID, startsOn, endsOn)
    (Proposal, error)`.
  - `reading_store.go`: implement `SetDates` in one transaction:
    `GetProposalForUpdate`, refuse `reading_proposal` with `ErrNotPicked`,
    replace only the dates sent, run `checkDateRange` on the resulting pair,
    write both columns, then `commitProposal`.
  - `handler.go`: register `PUT /v1/proposals/{id}/dates`. A `*string` cannot
    tell a missing field from `null`, so the request uses a small field type
    with `UnmarshalJSON`, which `encoding/json` also calls for `null`. A value
    of the wrong JSON type stays `400`.
  - `openapi.yaml`: add `setReadingDates` (tag Readings), extend the
    `proposal_not_picked` row, and correct "Dates can only be set here and
    when finishing" in `startReading`.

  **Done when** tests cover the cases under Testing, every `$ref` in the new
  operation resolves, and the three checks pass.
- [x] **3. Live check.** The repo has no database tests, so the SQL is proven
  only here. Run the built server over HTTP against a throwaway `postgres:17`
  container, not the local Compose database. **Done when** all of these hold,
  with no unexpected server error logged:
  - sending only the title keeps the author, and only the author keeps the
    title;
  - a book edit is returned by `GET /v1/books/{id}` and shown in
    `GET /v1/library`, with its cover, `created_by`, and `created_at`
    unchanged;
  - changing only the case or spacing of a book's own title answers `200`;
  - another book's title and author, in different case and spacing, answers
    `409` and changes nothing, also when only one field is sent and the stored
    one completes the match;
  - dates can be set, changed, and cleared on a `currently_reading` and an
    `already_read` proposal, with status and picked fields unchanged;
  - sending only `ends_on` keeps `starts_on`, and the reverse; a single date
    that contradicts the stored one answers `422` and changes nothing;
  - dates on an open proposal answer `409` and change nothing;
  - `401` without a token and `403` for a member, on both routes;
  - an edit that waits on a delete of the same book answers `404`.

  If Docker is unavailable, say so and leave this step unchecked.
  *Result:* run on 2026-12-17 over HTTP against a throwaway `postgres:17`
  container (goose applied 00001 to 00007). Every point above held, with no
  server error logged. Also checked: XP is unchanged; an edit that waits on
  another edit to the same title and author answers `409`; adding a book whose
  title is being edited away answers `201`; a single date that waits on a pick
  is checked against the start date that pick stored; and 50 rounds each of two
  simultaneous edits to different fields, on both routes, lost nothing.

## Files / areas

- `internal/book/`: `queries.sql`, `bookdb/` (generated), `book.go`,
  `store.go`, `handler.go`, `book_test.go` (fake), new `update_test.go`
- `internal/proposal/`: `queries.sql`, `proposaldb/` (generated),
  `proposal.go`, `reading.go`, `reading_store.go`, `handler.go`,
  `reading_test.go` (fake), new `dates_test.go`
- `openapi.yaml`

`main.go` does not change: both handlers are already registered.

## Data / contracts

### `PUT /v1/books/{id}`, operation `updateBook`, tag Books

Body: `title`, `author`, or both. A missing or `null` field counts as not sent,
the API's general rule, and keeps its value: a book always has both, so there
is nothing to clear. A field that is sent follows the rules of `createBook`:
trimmed, 1 to 200 characters, no NUL. Use a new schema, `UpdateBookRequest`,
with the same "render as text, never as HTML" notes as `CreateBookRequest`.
`cover_url` in the body is an unknown field, so it is `400`. Checks run in the
order of the other book admin routes, where a non-admin gets `403` whatever the
id or the body:

| Case | Answer |
|---|---|
| No valid token | `401` `unauthenticated` |
| Caller is not an admin | `403` `forbidden` |
| Id is not a positive integer | `404` `not_found`, `book not found` |
| Unusable JSON or unknown field | `400` `invalid_json` |
| Neither field sent | `422` `validation_failed`, `send title, author, or both` |
| A field sent is blank, too long, or has NUL | `422` `validation_failed` |
| Unknown id | `404` `not_found`, `book not found` |
| Another book has the resulting title and author | `409` `book_already_exists`, `another book already has this title and author` |
| Updated, or already equal | `200`, the `Book` |
| Unexpected failure | `500` `internal`, nothing changed |

"The same title and author" is the rule of `books_title_author_key`: trimmed
and ignoring case. A book never conflicts with itself, so fixing only its
capitals works. A book can be edited whatever the status of its proposals.
Its id, files, reviews, proposals, and XP do not change. Stored file paths use
the book id, so they stay valid; later download links use the new title as the
file name.

### `PUT /v1/proposals/{id}/dates`, operation `setReadingDates`, tag Readings

Body: `starts_on`, `ends_on`, or both, `YYYY-MM-DD` as in `startReading`. Each
field means:

| Sent | Effect |
|---|---|
| Missing | Keeps the stored date |
| `null` | Clears the stored date |
| A date | Replaces the stored date |

Clearing with `null` is an exception to the API's rule that `null` counts as
not sent, and to `finishReading`, where `null` keeps the stored date. The
operation's description must say so. Use a new schema,
`SetReadingDatesRequest`. Checks run in the order of `finishReading`:

| Case | Answer |
|---|---|
| No valid token | `401` `unauthenticated` |
| Id is not a positive integer | `404` `not_found`, `proposal not found` |
| Unusable JSON or unknown field | `400` `invalid_json` |
| Caller is not an admin | `403` `forbidden` |
| Neither date sent | `422` `validation_failed`, `send starts_on, ends_on, or both` |
| A bad date, or both sent with `ends_on` before `starts_on` | `422` `validation_failed` |
| Unknown id | `404` `not_found`, `proposal not found` |
| Proposal is `reading_proposal` | `409` `proposal_not_picked`, `the club has not started reading this proposal` |
| One date sent, and it puts `ends_on` before `starts_on` together with the stored one | `422` `validation_failed`, `ends_on must not be before starts_on` |
| Updated, or already equal | `200`, the `Proposal` as the caller sees it |
| Unexpected failure | `500` `internal`, nothing changed |

The same day for both dates is valid. Past and future dates are both valid.

### Concurrency

Retrying either call is safe: it sets the same values again. When two edits
change the same field, the last one wins; when they change different fields,
both are kept.

- **Book:** one `UPDATE` that keeps unsent fields from the current row, so no
  transaction is needed and no earlier read can be stale. The unique index
  decides a race with another edit or with `createBook`. An edit that waits on
  a delete of the book finds no row and answers `404`. Two edits that swap two
  books' titles at the same instant can deadlock; Postgres then cancels one,
  which answers `500` with nothing changed. That is accepted.
- **Dates:** the row lock makes the call run before or after a pick, a finish,
  or a delete, never in the middle. It then sees the current
  status and dates, so the range check always uses the dates that will be
  stored.

## Testing

`go test ./...` is the gate. Unit tests use the existing fakes, extended with
the store rules above. The fakes do not prove the SQL; step 3 does.

- **Book service:** a non-admin gets `ErrForbidden` and the store is not
  called; title only, author only, and both; a field not
  sent reaches the store as nil; values are trimmed before the store; neither
  field and each invalid field are refused before the store; `ErrNotFound`,
  `ErrDuplicate`, and an unexpected store error keep their identity when
  wrapped.
- **Book route:** every row of its table except `401`; an edit to the book's
  own title in other capitals; the cover survives an edit; `cover_url` in the
  body is `400`; nothing is stored on a refusal; a missing identity is `500`.
- **Dates service:** set both; set one and keep the other; clear one and keep
  the other; clear both; same day; neither date, a reversed pair, and impossible
  dates refused before the store; one date that contradicts the stored one; a
  non-admin never reaches the store.
- **Dates route:** every row of its table except `401`; both picked statuses;
  missing against `null` for each date; `{}` is `422`; a number as a date is
  `400`; status and picked fields are unchanged; a missing
  identity is `500`.
- **`401`:** `account.RequireAuth`'s own tests cover it, and step 3 checks it
  on both routes.

## Notes for the AI

- Follow `SetCover` for the book and `Finish` for the dates. The only new type
  beyond requests is the one for a date edit, needed to clear a date.
- `GetProposalForUpdate` is shared with start, finish, and delete; adding a
  column must not change their behavior.
- Authorize in the service from the session identity. The book handler also
  checks admin early, through the shared helper, only to fix the order of
  answers.
- Titles and authors are plain text from users. The API stores and returns
  them as they are; the schema tells a UI to render them as text.
- The `409` for a duplicate does not say which book conflicts.
- Never hand-edit generated code; use the sqlc command in `AGENTS.md`. The
  regenerated diff must hold only the two new queries and the `ends_on` column
  in `GetProposalForUpdate`.
- This work changes shared data behind an admin check, so
  `independentReview: when-sensitive` applies. It needs one commit that the
  user approves before the review.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":13932,"specSha256":"7147f6cb0f46cde0fccb7e6334a9a1f092f764bbd004f122712663d4b282bef3","branch":"refs/heads/feature/edit-books-and-reading-dates","head":"f5dea7a8d8764d2960490047e7dafe63c807ead4","baseRef":"refs/heads/main","baseCommit":"4c8187129f5ac469a79a69e19c3298746aba1de1","sourceTree":"a84b8907641855ebf3ef215a09077faca477d23a","landing":"local-merge","absentOptional":[]} -->

## Findings

None resolved by this work item.

## Independent review

**Status:** passed
**Target commit:** f5dea7a8d8764d2960490047e7dafe63c807ead4
**Base commit:** 4c8187129f5ac469a79a69e19c3298746aba1de1
**Base ref:** main
**Spec hash:** 7147f6cb0f46cde0fccb7e6334a9a1f092f764bbd004f122712663d4b282bef3
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-12-17T03:41:56Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-17T03:44:07Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

## Handoff

Review the active spec and the complete `4c8187129f5ac469a79a69e19c3298746aba1de1..f5dea7a8d8764d2960490047e7dafe63c807ead4` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

## Commands

- `go test -count=1 ./...`: pass
- `go vet ./...`: pass
- `go build ./...`: pass
- `gofmt -l .`: pass (no files listed)
- `git diff --check main...HEAD`: pass
- `sqlc generate` on a copy, compared with the committed code: unavailable (refused by the session's permission policy)
- OpenAPI lint on a copy: unavailable (same refusal)
- Built server and SQL against a throwaway `postgres:17`: unavailable (same refusal)

## Evidence

- Request validated: HEAD, the merge base with local `main`, and the spec hash match; only the two evidence files differ from the target.
- The complete delta was read: 18 files in `internal/book`, `internal/proposal`, `openapi.yaml`, and the spec, plus the migrations, library queries, delete and pick paths, and JSON decoder they depend on.
- Security: both routes sit behind `requireAuth`, both services refuse a non-admin before the store, and every query is parameterized.
- Both contract tables match the handler, service, and store order by reading; the route tests assert every row except `401`, which the spec assigns to `account.RequireAuth`.
- Generated code was compared with the SQL by reading: only the two new queries and the `ends_on` column differ. Every component `$ref` in the added OpenAPI text names an existing component.
- The spec records the builder's own live run of the SQL; it is builder evidence, not repeated here.

## Findings

- F-66 (P3, new, open)
- F-11, F-18, F-19, F-20 (P3, updated, still open)
- No P0 or P1 finding is `open` or `fixed`

## Remaining risk

- This review has no independent database evidence: the `UpdateBook` and `SetProposalDates` SQL, the `books_title_author_key` mapping to `409`, and the waits and races were checked only by reading. `go test ./...` uses fakes.
- The sqlc regeneration and the OpenAPI lint were unavailable, so generated-code drift and document validity were checked only by reading.
- The race detector was not run; `AGENTS.md` says this machine has no C compiler for it.
