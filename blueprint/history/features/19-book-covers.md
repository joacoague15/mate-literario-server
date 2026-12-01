# Feature: Book covers

**From build-plan:** feature 19
**Build attempt:** 1
**Branch:** feature/book-covers
**Status:** verified

## Goal

Each book can carry a cover image, so a UI can show the cover wherever it
shows the book. The cover is a link to an image hosted elsewhere: an admin
pastes an `https` address, the server stores it on the book, and every
response that returns a book returns it as `cover_url`.

## In scope

- A nullable `cover_url` column on `books` (new migration).
- `Book` gains `cover_url` everywhere a book is returned: `createBook`,
  `getBook`, and the `book` of each `listLibrary` entry.
- Two new admin-only operations: `setBookCover`
  (`PUT /v1/books/{id}/cover`) and `removeBookCover`
  (`DELETE /v1/books/{id}/cover`).
- Validation of the address (rules under Data / contracts).
- `openapi.yaml`: the `Book` schema and the two operations.
- Tests in `internal/book/` and `internal/library/`.

(The operation names are `operationId` values in `openapi.yaml`.)

## Out of scope

- Uploading an image, storing it in Supabase Storage, signed links, or any
  new setting. The owner chose an external address only.
- The server fetching, checking, resizing, or proxying the image. The server
  never requests the address; it only stores and returns the text.
- Setting a cover in `createBook`. Any member can add a book; only admins
  set covers.
- A cover on any response that does not already return a `Book` object
  (proposals, readings, comments, ratings, and book files carry only
  `book_id`).
- Editing a book's title or author, and a list of all books.

## Decisions made by the owner (2026-12-01)

- A cover is an external `https` address, not an upload.
- Only admins set or remove it.
- It is returned as `cover_url`.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] **1. Column and book reads.** Add
  `internal/database/migrations/00003_book_cover_url.sql` (goose Up and Down)
  with the column and check constraint under Data / contracts. Add
  `cover_url` to the column lists of `CreateBookIfAbsent`, `GetBookByKey`,
  and `GetBook` in `internal/book/queries.sql`; regenerate with sqlc. Add
  `CoverURL *string` to `book.Book`, map it in `toBook`, and add `cover_url`
  to `bookResponse` after `author`, as `*string` without `omitempty` so it
  encodes as `null`. Update the fake store and tests.
  **Done when:** `go test ./internal/book/` passes with route cases showing
  `"cover_url":null` on create (new and existing book) and on get for a book
  with no cover, and the address on get for a fake-store book that has one.

- [x] **2. Set and remove.** Add `SetBookCover :one` to
  `internal/book/queries.sql` (one `update ... returning` with the full
  column list; a null argument clears it); regenerate. Add
  `SetCover(ctx, id, coverURL *string) (Book, error)` to `Store` (unknown id
  returns `ErrNotFound`). Add `Service.SetCover` and `Service.RemoveCover`,
  each taking `account.Identity`: return a new `ErrForbidden`
  (`"admin access required"`) unless `caller.IsAdmin`, validate the address
  with a `validateCoverURL` function, then call the store. Add the two
  routes behind `requireAuth`, map `ErrForbidden` to `403 forbidden`, and
  follow the error table under Data / contracts. The PUT body is decoded
  with `api.DecodeJSON`; DELETE reads no body.
  **Done when:** `go test ./internal/book/` passes with cases for: an admin
  set (200, the book with the address); a second set replacing it; an admin
  remove (200, `cover_url` null) and a repeated remove (200, still null); a
  non-admin on both routes (403, book unchanged); an unknown or
  non-numeric id on both (404); malformed JSON (400); and a table test of
  `validateCoverURL` covering every rule and a valid address at exactly
  2000 characters.

- [x] **3. Library.** Add `b.cover_url` to `ListLibraryEntries` in
  `internal/library/queries.sql`; regenerate. Add `CoverURL *string` to
  `library.Book`, map it in `toEntry`, and add `cover_url` to the library's
  `bookResponse` after `author`, in the same position and form as step 1.
  Update the fake store and tests.
  **Done when:** `go test ./internal/library/` passes with a case listing
  two entries, one whose book has a cover (the address) and one without
  (`null`).

- [x] **4. API reference.** In `openapi.yaml`, add `cover_url` to the `Book`
  schema (type `[string, "null"]`, `format: uri`, listed in `required`,
  with the description under Data / contracts and an example), and add
  `setBookCover` and `removeBookCover` under `/v1/books/{id}/cover` in the
  style of `grantAdmin` / `revokeAdmin`, with every status in the error
  table. Reuse the existing shared responses and parameters where they
  match.
  **Done when:** `docker run --rm -v "${PWD}:/spec" redocly/cli lint
  /spec/openapi.yaml` reports the file valid with no new warnings compared
  with a run on `main`, and the reference has 39 operations (37 today).

- [x] **5. Database check and final gate.** With `docker compose up -d db`
  and the API started once so migration 3 applies, confirm in `psql` that
  `\d books` shows `cover_url` and its check, and run each changed or new
  query once with `explain` (reading and writing no rows). If Docker is
  unavailable, record plainly in this spec that the migration and SQL were
  verified by reading only. Then run `gofmt -l .` (no output),
  `go vet ./...`, `go build ./...`, and `go test ./...`, and confirm with
  `git diff --stat` that generated changes are limited to
  `internal/book/bookdb/` and `internal/library/librarydb/`, plus any other
  package whose generated `models.go` gains the new `Book` field.
  **Done when:** all four commands pass, the database result (or the
  reading-only note) is recorded under Testing, and no unexpected generated
  file changed.

- [x] **6. Repair F-49.** In `openapi.yaml`, remove `minLength` and
  `maxLength` from `SetBookCoverRequest.cover_url`: a validator applies
  them before trimming, while the server counts after trimming. Keep the
  limits in the description. Mark F-49 `fixed`.
  **Done when:** the `redocly/cli lint` command from step 4 still reports
  the file valid with the same 4 warnings, and the final gate from step 5
  passes again.

## Files / areas

- `internal/database/migrations/00003_book_cover_url.sql` (new)
- `internal/book/`: `queries.sql`, `bookdb/` (generated), `store.go`,
  `book.go`, `handler.go`, tests
- `internal/library/`: `queries.sql`, `librarydb/` (generated), `store.go`,
  `library.go`, `handler.go`, tests
- Other `*db/models.go` files, only if sqlc regenerates the shared `Book`
  model there
- `openapi.yaml`

No new package, dependency, setting, or change to `main.go` (the book
handler already receives `accounts.RequireAuth`, which puts the caller's
`account.Identity`, including `IsAdmin`, in the context).

## Data / contracts

### Stored

```sql
alter table books
    add column cover_url text
    check (cover_url is null
           or (cover_url ilike 'https://%' and length(cover_url) <= 2000));
```

- `null` means no cover. Every existing book starts with `null`; there is no
  backfill. The Down migration drops the column.
- The check is the database's backstop; the full rules live in Go. It uses
  `ilike` because the scheme is compared case-insensitively (corrected
  during `/implement`: `like` would have rejected `HTTPS://`, which the
  address rules accept).

### `Book.cover_url`

- JSON string or `null`, always present, placed after `author`.
- The address exactly as the admin sent it, after trimming surrounding
  whitespace. Not normalized or rewritten.
- The server does not fetch it or guarantee it still works. A UI must cope
  with an image that fails to load.
- It is admin-entered text pointing to another site. A UI uses it only as
  an image source, never as HTML or a page link. The OpenAPI description
  says so.

### Address rules (`validateCoverURL`)

A valid `cover_url`, after trimming:

- is 1 to 2000 characters;
- has no whitespace or control characters (which also excludes NUL);
- parses with `net/url` as an absolute URL whose scheme is exactly `https`
  (compared case-insensitively) and whose host is not empty;
- has no user info (`user:pass@`).

Anything else, including a missing or `null` field, an empty string,
`http://`, `data:`, and `javascript:`, is `422 validation_failed` with the
message `cover_url must be an https URL of at most 2000 characters`.

### Operations

| Operation | Request | Success |
|---|---|---|
| `setBookCover` `PUT /v1/books/{id}/cover` | `{"cover_url": "https://..."}` | `200` with the `Book` |
| `removeBookCover` `DELETE /v1/books/{id}/cover` | no body read | `200` with the `Book`, `cover_url` null |

- Both are admin-only, checked in the service from the session's identity.
- Both are safe to retry: setting replaces any existing cover, and removing
  a cover that is not there changes nothing and still answers `200`.
- Each is one `update ... returning` statement, so no transaction is needed
  and the last write wins.

| Case | Status | `code` |
|---|---|---|
| No or invalid session | 401 | existing `Unauthenticated` response |
| Caller is not an admin | 403 | `forbidden`, message `admin access required` |
| Id is not a positive integer, or no such book | 404 | `not_found`, message `book not found` |
| Body is not valid JSON, has unknown fields, or has trailing data (PUT) | 400 | the existing `api.WriteInvalidJSON` response |
| Address breaks a rule (PUT) | 422 | `validation_failed` |
| Anything unexpected | 500 | `internal` |

Order of checks: authentication, admin, path id, body, address, then the
book lookup. A non-admin therefore always gets `403`, whatever the id or
body.

### Unchanged

- `createBook` request and statuses; it neither accepts nor sets a cover.
- Who may read books: every member sees `cover_url`.
- Every existing field, order, and pagination rule. The change to `Book` is
  additive.

## Testing

- Unit tests use each package's fake store, as today. The book fake gains
  `SetCover`.
- The migration and the changed SQL are not run by any automated test (true
  of every query in the repo). Step 5 checks them once against the local
  database, or records that they were verified by reading only.
- No server is started for an end-to-end call unless `/check` is requested.
- Final gate: `gofmt -l .`, `go vet ./...`, `go build ./...`,
  `go test ./...`. Observed before this spec on `main` at `3a25d49`:
  `gofmt -l .` printed nothing and vet, build, and tests passed.
- Step 5 result (2026-12-01, local Compose database at goose version 2):
  the Up statement of migration 3, `\d books`, an `explain (costs off)` of
  each changed or new query (`CreateBookIfAbsent`, `GetBookByKey`,
  `GetBook`, `SetBookCover` with an address and with null, and the
  `ListLibraryEntries` joins with `b.cover_url`), and the Down statement
  were run in `psql` inside one transaction that was rolled back. Observed:
  `cover_url text` nullable with `books_cover_url_check`; all six
  statements planned without error; Down removed the column and the check;
  after the rollback the column does not exist. This deviates from the step
  as written: the API was not started, so goose itself did not apply the
  migration and the local database is unchanged. No row was read or
  written, and no endpoint was called on a running server.

## Notes for the AI

- Follow existing patterns: `meeting` or `attendance` for the
  `ErrForbidden` admin check in the service and its `403` mapping;
  `grantAdmin` / `revokeAdmin` for a PUT/DELETE pair that returns the
  resource; `meetingResponse.Location` for a `*string` that encodes as
  `null`.
- The book and library packages each have their own `bookResponse`; change
  both and keep their field order identical.
- Add a new numbered migration; never edit `00001` or `00002`.
- Never hand-edit generated code; regenerate with
  `MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src" -w /src
  sqlc/sqlc:1.29.0 generate`.
- Do not fetch the address from the server, and do not add an image proxy,
  an allow-list of hosts, or a content-type check: none is required.
- Update `openapi.yaml` in the same change, as `AGENTS.md` requires.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":12451,"specSha256":"94c28532d9dad8f9a43dfbcee90d800499e5ac4d9a5b26724254181b565d327d","branch":"refs/heads/feature/book-covers","head":"b0765fe4650ed9977772845dd7ac0925f8b4c6e9","baseRef":"refs/heads/main","baseCommit":"3a25d4983a9ae4d9625bf69d62b51b5183627995","sourceTree":"0225bbf5fde7effb99a45463bd71c1b9f5b95c91","landing":"local-merge","absentOptional":[]} -->

## Findings

### 19/F-49 [P3] closed - The reference caps `cover_url` before trimming, the server after

**File:** openapi.yaml:1606
**Found:** 2026-12-01 by /audit (scope: current; lens: quality)
**Why it matters:** `SetBookCoverRequest.cover_url` declares `minLength: 1`
and `maxLength: 2000`, which a schema validator applies to the raw string.
`validateCoverURL` (internal/book/book.go:136) trims first, as the
description says. So a 2000-character address with a surrounding space is
accepted by the server but rejected by a client generated from the schema,
and `" "` passes `minLength` but is a `422`. `CreateBookRequest` should be
checked for the same pattern when this is fixed. No effect on the server.
**Suggested fix:** Drop `minLength` and `maxLength` from the schema and keep
the limits in the description, or state in the description that they apply
after trimming. Current requirement lost: None.
**Resolution:** 2026-12-01 (builder, Feature 19 step 6): removed `minLength` and `maxLength` from `SetBookCoverRequest.cover_url`; the description keeps the 1 to 2000 limit and says it applies after trimming. `redocly/cli lint` still reports the file valid with 4 warnings. `CreateBookRequest` was not changed. Awaiting re-review.
Closed 2026-12-01 by /audit independent (scope: current, Feature 19, target
b0765fe). `openapi.yaml` was in the reviewed set. Re-examined at
openapi.yaml:1598-1612: `SetBookCoverRequest.cover_url` now declares only
`type: string` and `format: uri`, with no `minLength` or `maxLength`, and
its description states the 1 to 2000 limit applies after trimming, which is
what `validateCoverURL` does (internal/book/book.go:136-140). The original
defect is gone and the repair changed nothing else in the schema. The
reviewer did not run `redocly/cli lint`; the file still has 39
`operationId` entries. The remaining `format: uri` is a separate matter,
recorded as F-51.

## Independent review

**Status:** passed
**Target commit:** b0765fe4650ed9977772845dd7ac0925f8b4c6e9
**Base commit:** 3a25d4983a9ae4d9625bf69d62b51b5183627995
**Base ref:** main
**Spec hash:** 94c28532d9dad8f9a43dfbcee90d800499e5ac4d9a5b26724254181b565d327d
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-12-01T15:34:42Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-01T15:37:19Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`, `git merge-base main HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain -uall`: pass (HEAD equals the target, the merge base with `main` equals the base commit, the spec hash matches, and only `blueprint/context/review.md` and `blueprint/context/findings.md` differ from the target)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test -count=1 ./...`: pass (every package with tests reported `ok`)
- `go test -count=1 -cover ./internal/book/ ./internal/library/`: pass (80.1% and 72.5%)
- `go test -race ./...`: unavailable (needs cgo and a C compiler, which this machine lacks)
- `docker run ... redocly/cli lint /spec/openapi.yaml`: unavailable (not a declared project command in `AGENTS.md`; not run by the reviewer)
- Migration 3 applied by goose, and the cover endpoints called on a running server: unavailable (the reviewer started no server and did not touch a database)

### Evidence

- Read the complete `3a25d49..b0765fe` delta (30 files): `internal/book` (service, handler, store, queries, generated code, tests), `internal/library` (same), `internal/database/migrations/00003_book_cover_url.sql`, the `Book` field added to twelve generated `models.go` files, and `openapi.yaml`. The request and findings files were excluded from the code scope.
- Security: both cover routes sit behind `requireAuth`; the admin check runs in the handler before the id or body is looked at and again in the service (internal/book/handler.go:134-148, book.go:104-106, :122-124). `IsAdmin` comes from the session lookup on each request (internal/account/store.go:123). The PUT body goes through `api.DecodeJSON` (64 KiB cap, unknown fields and trailing data refused). The server never requests the stored address.
- Contract: the handler order is identity, admin, path id, body, address, book lookup, as the spec's error table requires; `cover_url` is a `*string` without `omitempty` placed after `author` in both `bookResponse` types; `openapi.yaml` has 39 `operationId` entries and lists every status in the error table for both operations.
- Database, by reading only: the migration follows the goose layout of `00002_sessions.sql`; the generated SQL matches both `queries.sql` files; `SetBookCover` is one primary-key `update ... returning`; a null argument clears the column.
- A scratch program outside the project ran the same `net/url` checks as `validateCoverURL` on 14 addresses: every accepted value starts with `https://` in some letter case, so it also passes the database check; it also showed the inputs recorded in F-51.
- Tests: `cover_test.go` covers every address rule, the 2000-character limit, set, replace, remove, repeated remove, 403 for a non-admin on every id and body, 404, 400, 422, a store failure, and a missing identity. No skipped, focused, or placeholder test was found in the delta.
- Ledger: F-49 closed; F-11, F-32, F-48 and F-50 re-examined and still open; F-51 added.

### Findings

- F-51 [P3] open (new): `cover_url` accepts characters that `format: uri` and a careless UI do not expect
- F-48 [P3] open (re-examined): the cover column and its store path have no automated run, and goose has not applied migration 3
- F-50 [P3] open (re-examined): the project overview still lists book covers as undecided
- F-11 [P3] open (re-examined): book store database calls run without a deadline, now including `SetCover`
- F-32 [P3] open (re-examined): no test registers all handlers on one mux
- F-49 [P3] closed: the reference no longer caps `cover_url` before trimming
- No P0 or P1 finding is `open` or `fixed` in the ledger

### Remaining risk

- Migration 3 has never been applied by goose, and neither `PgStore.SetCover` nor the cover endpoints have run against a database. A migration that fails would stop the server at startup, so run the stack once locally before deploying (F-48).
- `go test -race ./...` is unavailable on this machine; the delta adds no goroutine or shared state.
- `redocly/cli lint` was not run by the reviewer; the builder's recorded result (valid, 4 warnings) is not independently confirmed.
- The combined route registration in `main.go` was checked by reading, not by starting the binary (F-32).
- A cover is an image on a site an admin chose, so that site sees each member's request when a UI shows the cover. This is the owner's recorded decision, not a defect.

## Try it now

Run or do:

Rebuild the local stack (this applies migration 3 to your local database), log in with an account that exists there, and list each proposed book with its cover (PowerShell, Docker Desktop running; put your own email and password in the second line):

```powershell
docker compose up --build -d
$s = Invoke-RestMethod -Method Post http://localhost:8080/v1/sessions -ContentType application/json -Body '{"email":"<your email>","password":"<your password>"}'
(Invoke-RestMethod "http://localhost:8080/v1/library?status=reading_proposal" -Headers @{ Authorization = "Bearer $($s.token)" }).entries.book | Select-Object id, title, cover_url
```

Expected:

One row per open proposal, with the book's id and title and an empty `cover_url`, because no book has a cover yet:

```text
id   title           cover_url
--   -----           ---------
<id> <book's title>
```

If your local database has no open proposal, the output is empty; use `status=currently_reading` or `status=already_read` in the third line instead.

This proves:

The server starts with migration 3 applied, and the library returns a `cover_url` field (null) with each book. It does not exercise setting or removing a cover.
