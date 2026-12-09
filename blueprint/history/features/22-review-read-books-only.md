# Feature: Review read books only

**From build-plan:** feature 22
**Build attempt:** 1
**Branch:** feature/review-read-books-only
**Status:** verified

## Goal

A member can rate a book, or add a comment to it, only once the club is
reading it or has read it. A book that is only proposed (or only in the
catalog) is not ready to be reviewed: `PUT /v1/books/{id}/rating` and
`POST /v1/books/{id}/comments` refuse it with `409 book_not_read`. Ratings and
comments that already exist on such books stay as they are.

"Reviewable" means: the book has at least one proposal, ever, whose status is
`currently_reading` or `already_read`. Checking the whole history (not only the
latest proposal) keeps a read book reviewable after it is proposed again, and
covers an admin's direct add, which creates a `currently_reading` proposal
(`internal/reading/queries.sql`, `CreateReadingProposal`).

## In scope

- One new sqlc query per package (`internal/rating/queries.sql`,
  `internal/comment/queries.sql`) that answers "does the book exist, and is it
  reviewable" in one statement.
- `rating.PgStore.Rate` and `comment.PgStore.Create` use it; each package gets
  its own `ErrBookNotRead` sentinel, mapped to `409 book_not_read` by its
  handler.
- Unit tests in the service and HTTP layers of both packages (fake stores
  learn the new rule).
- `openapi.yaml`: a shared `BookNotRead` response, a `409` on both writes, and
  the two descriptions that today say "on any book whatever its status".
- Package doc comments in `rating.go` and `comment.go` that say "any book".

## Out of scope

- Reads: `GET /v1/books/{id}/rating` and `GET /v1/books/{id}/comments` stay
  open for any existing book (a proposed book just shows what it has, usually
  nothing).
- Editing (`PUT /v1/comments/{id}`) and deleting (`DELETE /v1/comments/{id}`)
  an existing comment: unchanged, whatever the book's status. This is how
  "existing comments stay as they are" is honoured.
- Existing ratings and comments on proposed books: kept, still listed in the
  summary and the comment list. No migration, no cleanup.
- Changing a rating is the same `PUT` as adding one, so an existing rating on a
  book that is not reviewable can no longer be changed until the club reads
  the book. Accepted (decided in the planning conversation).
- Changing how an admin's direct add works (Feature 7). It stays
  `currently_reading`; either status is reviewable, so this feature does not
  depend on it.
- A schema change, a new index, or a transaction around the check.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then review the whole
feature once. `workflow.checkpointCommits` is `disabled`: no commits per step;
`/complete` makes the single feature commit on
`feature/review-read-books-only`. Run `gofmt -l .`, `go build ./...`,
`go vet ./...` and `go test ./...` at the end of every step.

The planning edits to `blueprint/build-plan.md` and
`blueprint/context/project-overview.md` (item 22) are uncommitted on `main`;
create the branch from the current working tree so they travel with this
feature and land in its commit.

## Build steps

- [x] **1. Ratings: refuse books that are not reviewable.**
  - `internal/rating/queries.sql`: add `GetBookReviewability :one` (shape in
    Data / contracts). Keep `BookExists` (still used by `Reviews`).
  - Confirm `sqlc.yaml` gives the rating package a schema that includes
    `proposals` and the `proposal_status` enum (it reads the migrations), then
    regenerate sqlc (Git Bash command in `AGENTS.md`). Never hand-edit
    `ratingdb`.
  - `internal/rating/rating.go`: add
    `ErrBookNotRead = errors.New("this book can be reviewed only once the club is reading it or has read it")`;
    document it on `Store.Rate`; update the package doc ("any member can score
    any book" → any book the club is reading or has read).
  - `internal/rating/store.go`: `Rate` calls the new query first: no book →
    `ErrBookNotFound`; book not reviewable → `ErrBookNotRead`; otherwise
    upsert. Update its comment: proposals are never deleted and their status
    only moves forward, so the check and the write need no transaction.
  - `internal/rating/handler.go`: `writeServiceError` maps `ErrBookNotRead` to
    `409`, code `book_not_read`, message `ErrBookNotRead.Error()`.
  - Tests (fake store learns a set of reviewable books; see Testing).
  - **Done when:** the new rating tests pass, existing ones still pass, and
    `go test ./...` is green.

- [x] **2. Comments: refuse new comments on books that are not reviewable.**
  - `internal/comment/queries.sql`: add the same `GetBookReviewability :one`.
    Keep `BookExists` (still used by `List`). Regenerate sqlc.
  - `internal/comment/comment.go`: add `ErrBookNotRead` with the same text as
    the rating one; document it on `Store.Create`; update the package doc
    ("any member can comment on any book").
  - `internal/comment/store.go`: `Create` checks reviewability before the
    insert, with the same mapping as ratings. `Update`, `Delete` and `List`
    are untouched.
  - `internal/comment/handler.go`: map `ErrBookNotRead` to `409 book_not_read`.
  - Tests (see Testing).
  - **Done when:** the new comment tests pass, edit and delete tests are
    unchanged and green, and `go test ./...` is green.

- [x] **3. API reference.**
  - `openapi.yaml`: add `components.responses.BookNotRead` ("The club is not
    reading this book and has not read it, so it cannot be reviewed yet. Error
    code: `book_not_read`, message `this book can be reviewed only once the
    club is reading it or has read it`.").
  - `PUT /v1/books/{id}/rating`: replace "Any member, on any book whatever its
    status" with the new rule; note an existing rating on such a book cannot
    be changed; add `"409": { $ref: "#/components/responses/BookNotRead" }`.
  - `POST /v1/books/{id}/comments`: same description change. Its `409` now
    has two codes, so replace the `AlreadyCommented` ref with an inline
    response, following the start-reading `409` (`proposal_not_open` /
    `reading_in_progress`): a `description: |` naming error code
    `book_not_read` (checked first) and error code `already_commented`, with
    `schema: { $ref: "#/components/schemas/Error" }`. Delete the
    `AlreadyCommented` component if nothing else references it.
  - State the precedence in both descriptions: `422` (bad body) before `404`
    (unknown book) before `409 book_not_read`; for comments
    `book_not_read` before `already_commented`.
  - **Done when:** both operations document the `409`, no description still
    says "whatever its status" for these writes, and `go test ./...` is green.

## Files / areas

- `internal/rating/queries.sql`, `internal/rating/ratingdb/` (generated),
  `internal/rating/rating.go`, `store.go`, `handler.go`, `rating_test.go`,
  `handler_test.go`
- `internal/comment/queries.sql`, `internal/comment/commentdb/` (generated),
  `internal/comment/comment.go`, `store.go`, `handler.go`, `comment_test.go`,
  `handler_test.go`
- `openapi.yaml`
- `blueprint/build-plan.md`, `blueprint/context/project-overview.md` (item 22
  line already written during planning)

## Data / contracts

New query, identical in both packages:

```sql
-- name: GetBookReviewability :one
-- A book is reviewable once any of its proposals is being read or was read.
-- Proposals are never deleted and only move forward, so a reviewable book
-- stays reviewable.
select exists (select 1 from books b where b.id = sqlc.arg(book_id))::boolean as book_exists,
       exists (select 1 from proposals p
               where p.book_id = sqlc.arg(book_id)
                 and p.status in ('currently_reading', 'already_read'))::boolean as reviewable;
```

Error response (existing `Error` schema, written by `api.WriteError`):

```json
{ "error": { "code": "book_not_read", "message": "this book can be reviewed only once the club is reading it or has read it" } }
```

Status precedence:

| Endpoint | Order |
|---|---|
| `PUT /v1/books/{id}/rating` | `400` bad JSON → `422` bad score → `404` unknown or malformed book id → `409 book_not_read` → `200` |
| `POST /v1/books/{id}/comments` | `400` bad JSON → `422` bad body → `404` unknown or malformed book id → `409 book_not_read` → `409 already_commented` → `201` |

Unchanged: `GET` rating, `GET` comments, `PUT`/`DELETE /v1/comments/{id}`.

## Testing

Unit tests only, with the existing fake stores; the repository has no
database-backed tests, so the SQL itself is not covered automatically.

- `internal/rating/rating_test.go`: the fake store gains a reviewable-book
  check that returns `ErrBookNotRead` without writing. Cases: rating a
  reviewable book succeeds; a non-reviewable book returns `ErrBookNotRead` and
  `writes` stays 0; an invalid score on a non-reviewable book is still the
  `ValidationError` (store never called); an unknown book is still
  `ErrBookNotFound`; `Get` on a non-reviewable book still returns its summary
  (including a pre-existing score seeded into the fake).
- `internal/rating/handler_test.go`: `PUT` on a non-reviewable book →
  `409 book_not_read` with the exact message; `GET` on it → `200`.
- `internal/comment/comment_test.go`: creating on a non-reviewable book
  returns `ErrBookNotRead` and writes nothing; it wins over
  `ErrAlreadyCommented` when the member already has a live comment there;
  editing and deleting a pre-existing comment on a non-reviewable book still
  work.
- `internal/comment/handler_test.go`: `POST` on a non-reviewable book →
  `409 book_not_read`; an invalid body there is still `422`.
- Optional manual check if Docker is running (`docker compose up --build`):
  sign up, add a book, propose it, `PUT` a rating → `409`; start a reading of
  that proposal as an admin, `PUT` again → `200`. Record it only if run.

## Notes for the AI

- Keep each package self-contained, like the existing duplicated
  `ErrBookNotFound` and `BookExists`; do not create a shared package for one
  query.
- The `::boolean` casts make sqlc generate plain `bool` fields; if the
  generated row type differs, adjust the store, not the generated file.
- Existing fakes use a single `knownBook`; add the reviewable set without
  changing what current tests rely on (make `knownBook` reviewable by default
  and add a second, known but not reviewable, book id).
- Status transitions are forward only (`MarkProposalCurrentlyReading`,
  `MarkProposalAlreadyRead`), which is what makes the unlocked check safe. If
  you find code that moves a proposal backward, stop and report it.
- Update `openapi.yaml` in the same change as the handlers (project rule).
- Built: sqlc 1.29 rejected the unaliased query ("column reference \"id\" is
  ambiguous"), so the columns are qualified with table aliases. The
  `AlreadyCommented` response component had no other user once the comment
  `409` went inline, so it was replaced by `BookNotRead`; its message now lives
  in the inline description.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":10986,"specSha256":"c04728c748e6172843ac0e9a4aee523f2e686f458d99665402a85e7ef436c545","branch":"refs/heads/feature/review-read-books-only","head":"674899f4d5b187c853beb667a5ea7558808ea9a3","baseRef":"refs/heads/main","baseCommit":"674899f4d5b187c853beb667a5ea7558808ea9a3","sourceTree":"e2c9a72632cede4ece9fc41336d4664955685c9f","landing":"local-merge","absentOptional":[]} -->

## Try it now

Run or do: start the stack with `docker compose up --build` (needs `.env`), then in PowerShell:

```powershell
$base = "http://localhost:8080"
$s = Invoke-RestMethod -Method Post "$base/v1/users" -ContentType application/json -Body '{"email":"try22@example.com","password":"pw","display_name":"Try"}'
$h = @{ Authorization = "Bearer $($s.token)" }
$b = Invoke-RestMethod -Method Post "$base/v1/books" -Headers $h -ContentType application/json -Body '{"title":"Try 22","author":"Someone"}'
Invoke-RestMethod -Method Post "$base/v1/books/$($b.id)/proposals" -Headers $h -ContentType application/json -Body '{}' | Out-Null
try { Invoke-RestMethod -Method Put "$base/v1/books/$($b.id)/rating" -Headers $h -ContentType application/json -Body '{"score":8}' } catch { $_.Exception.Response.StatusCode.value__; $_.ErrorDetails.Message }
```

(Use a new email on a second run.)

Expected:

```
409
{"error":{"code":"book_not_read","message":"this book can be reviewed only once the club is reading it or has read it"}}
```

This proves: the real database query treats a book whose only proposal is `reading_proposal` as not reviewable, and the rating endpoint refuses it with the documented `409`.
