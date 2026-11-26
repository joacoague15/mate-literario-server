# Feature: Book catalog

**From build-plan:** feature 3
**Build attempt:** 1
**Branch:** feature/book-catalog
**Status:** verified

## Goal

Members build the club's catalog. Any logged-in member can add a book by title
and author, and anyone logged in can view a book's details. A book is unique
on its trimmed, case-insensitive title and author. Adding a book that already
exists returns the existing book, so a client always gets back an id it can
use (Feature 4 proposes books by id).

Decisions taken during `/feature` (user-confirmed 2026-11-26):

- **Who adds books:** any authenticated member, not only admins. This answers
  the overview's open question "Who adds catalog books (Feature 3)".
- **Duplicates:** find-or-create. A new book returns `201`; a duplicate
  returns `200` with the existing book.

## In scope

- `POST /v1/books`: any authenticated member. Body `{"title","author"}`.
  - Both fields are trimmed of surrounding whitespace and must be 1 to 200
    characters (runes) after trimming.
  - A new book is stored with its trimmed values and `created_by` = the
    caller from the session. Returns `201` with the book.
  - If a book with the same `lower(btrim(title))` and `lower(btrim(author))`
    already exists, nothing is written. Returns `200` with the existing book
    as stored, keeping its original casing and its original `created_by`.
- `GET /v1/books/{id}`: any authenticated member. Returns `200` with the book.
  A missing id, or anything other than a positive integer, returns `404`.
- `openapi.yaml`: both operations, a `BookID` parameter, a `BookNotFound`
  response, and `CreateBookRequest` and `Book` schemas.
- A shared `api.WriteInvalidJSON` helper, so both packages send the same
  `invalid_json` message. `account` switches to it, and its behavior does not
  change.
- `main.go`: register the book routes next to the account routes.

## Out of scope

- Listing or searching the catalog. The Library (Feature 8) lists books by
  proposal status.
- Editing or deleting books, and admin-only catalog rules.
- Proposals, pitches, comments, ratings, the average rating, and book files
  (Features 4, 12, 13, 14). The book page gets those fields when those
  features land.
- Showing the creator's display name. `created_by` is the user id only, and
  adding a field later does not break clients.
- Collapsing whitespace inside a title or author. The database key trims only
  the ends, and this feature matches it exactly.
- Open findings F-03, F-04, F-06, and F-07 belong to separate `/fix` work.
- Database integration tests (not opted in) and CORS.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review.
`workflow.checkpointCommits` is `disabled`. `/complete` creates the single
feature commit on `feature/book-catalog`. Member-supplied text is written to a
shared persisted table, so the configured `when-sensitive` independent review
applies before `/complete`.

## Build steps

- [x] **1. Queries and store.**
  - Add `internal/book/queries.sql`:
    - `CreateBookIfAbsent :one`: `insert into books (title, author,
      created_by) values (...) on conflict ((lower(btrim(title))),
      (lower(btrim(author)))) do nothing returning id, title, author,
      created_by, created_at`. Check that sqlc 1.29 accepts this expression
      conflict target. If it does not, use a bare `on conflict do nothing`
      with a comment. `books_title_author_key` is the table's only unique
      index besides the identity PK.
    - `GetBookByKey :one`: select the same columns `where lower(btrim(title))
      = lower(btrim(sqlc.arg(title))) and lower(btrim(author)) =
      lower(btrim(sqlc.arg(author)))`.
    - `GetBook :one`: the same columns by `id`.
  - Add a second `sql` entry to `sqlc.yaml`: queries
    `internal/book/queries.sql`, package `bookdb`, out `internal/book/bookdb`,
    `pgx/v5`, with the same `timestamptz` -> `time.Time` override. Regenerate
    with the sqlc Docker command from `AGENTS.md`. Never hand-edit the output.
  - `internal/book/store.go`, a `PgStore` with:
    - `FindOrCreate(ctx, title, author string, createdBy int64) (Book, bool,
      error)`. It runs `CreateBookIfAbsent`. On `pgx.ErrNoRows` (a conflict),
      it runs `GetBookByKey` and returns `created=false`. Books are never
      deleted, and under READ COMMITTED the second statement sees the row
      that caused the conflict, so this needs no transaction. If the lookup
      still finds no row, that is an unexpected error (wrapped, which gives
      a 500).
    - `Get(ctx, id int64) (Book, error)`, which maps no rows to `ErrNotFound`.
  - **Done when:** `go build ./...` and `go vet ./...` pass, and the generated
    `internal/book/bookdb` exists and builds.

- [x] **2. Service and validation.**
  - `internal/book/book.go`:
    - the `Book` type (`ID`, `Title`, `Author`, `CreatedBy int64`,
      `CreatedAt time.Time`)
    - `ErrNotFound`, and a `ValidationError{Field, Message}` that mirrors
      `account`'s
    - a consumer-owned `Store` interface (`FindOrCreate`, `Get`)
    - `Service` with `Create(ctx, callerID int64, title, author string)
      (Book, bool, error)` and `Get(ctx, id int64) (Book, error)`
  - Validation trims with `strings.TrimSpace` and counts runes with
    `utf8.RuneCountInString`. Messages: `title must be 1 to 200 characters`
    and `author must be 1 to 200 characters`. Check title first.
  - **Done when:** service tests pass with a hand-written fake store. They
    cover blank, whitespace-only, and 201-rune fields (rejected), 200-rune
    and multibyte fields at the limit (accepted), trimmed values reaching the
    store, the `created` flag passing through, and not-found passing through.

- [x] **3. HTTP handler, routing, and the shared helper.**
  - Move `writeInvalidJSON` from `internal/account/handler.go` into
    `internal/api` as `WriteInvalidJSON(w)`, with the message unchanged.
    Update the `account` call sites.
  - `internal/book/handler.go`:
    - `NewHandler(svc *Service, logger *slog.Logger, requireAuth
      func(http.Handler) http.Handler)`
    - `Register(mux)` adds `POST /v1/books` and `GET /v1/books/{id}`, both
      wrapped in `requireAuth`
    - the caller comes from `account.IdentityFrom(r.Context())` (identity
      missing gives a logged 500, like `account`)
    - the request body is decoded with `api.DecodeJSON` into `{title,
      author}`
    - status mapping: `201` created, `200` existing, `400` `invalid_json`,
      `422` `validation_failed` (the message names the field), `404`
      `not_found` with the message `book not found`, `500` `internal` (logged
      with the request id)
    - `{id}` is parsed like `pathUserID`: anything other than a positive
      int64 is a `404`
  - The response body is `Book`: `id` and `created_by` as strings, `title`,
    `author`, and `created_at` as RFC 3339 UTC.
  - `main.go`: build `book.NewHandler(book.NewService(book.NewStore(pool)),
    logger, accounts.RequireAuth)` and pass one register func that calls both
    `accounts.Register` and `books.Register`.
  - **Done when:** `httptest` handler tests pass. They use a stub
    `requireAuth` that injects an identity, plus a pass-through that injects
    none. They cover:
    - create returns 201 with the body shape, and the duplicate returns 200
      with the existing book
    - unknown field, trailing data, and non-JSON bodies give 400
    - a blank title gives 422
    - GET returns 200 for an existing book, and 404 for an unknown id, `0`,
      `-1`, and `abc`
    - a missing identity gives 500

    Existing `account` tests still pass.

- [x] **4. OpenAPI and final gate.**
  - `openapi.yaml`:
    - `/v1/books` `post` with `bearerAuth`, `201`/`200` -> `Book`, and
      `400`, `401`, `422`, `500`. Its description says a duplicate title +
      author (trimmed, ignoring case) returns the existing book with `200`
      and writes nothing.
    - `/v1/books/{id}` `get` with `200` -> `Book`, and `401`, `404`
      (`BookNotFound`), `500`
    - components: a `BookID` parameter (worded like `UserID`), a
      `BookNotFound` response, `CreateBookRequest` (`additionalProperties:
      false`, both fields required, with trimming and the 1-200 character
      rule described), and `Book`
    - the `title` and `author` descriptions note that they are member-entered
      plain text and that a UI must render them as text, not HTML
  - **Done when:** `gofmt -l .` prints nothing, and `go vet ./...` and
    `go test ./...` pass. If Docker Desktop is running, a live smoke test runs
    against `docker compose up --build`: sign up, then POST a book (201),
    POST it again with different case and spacing (200, same id), and GET it
    by id (200). Record whether this smoke test was run.

## Files / areas

- `internal/book/` (new): `book.go`, `store.go`, `handler.go`,
  `queries.sql`, `bookdb/` (generated), `book_test.go` (service + fake
  store), `handler_test.go`
- `internal/api/respond.go`: `WriteInvalidJSON`
- `internal/account/handler.go`: uses `api.WriteInvalidJSON`
- `sqlc.yaml`: second `sql` entry
- `main.go`: route registration
- `openapi.yaml`
- No migration. The `books` table and the `books_title_author_key` index
  already exist in `internal/database/migrations/00001_initial_schema.sql`.

## Data / contracts

Table `books` (existing): `id bigint identity`, `title text not null`,
`author text not null` (both are `btrim`-non-blank by CHECK),
`created_by bigint not null -> users`, `created_at timestamptz default now()`.
Unique index `books_title_author_key` on `(lower(btrim(title)),
lower(btrim(author)))`.

`POST /v1/books`, with `Authorization: Bearer <token>`:

```json
{ "title": "Rayuela", "author": "Julio Cortázar" }
```

`201` new / `200` existing:

```json
{
  "id": "12",
  "title": "Rayuela",
  "author": "Julio Cortázar",
  "created_by": "3",
  "created_at": "2026-11-26T18:00:00Z"
}
```

`GET /v1/books/{id}` returns `200` with the same `Book` shape.

Errors use the existing shape `{"error":{"code","message"}}`:

| Status | Code | When |
|---|---|---|
| 400 | `invalid_json` | Not one JSON object, unknown field, trailing data, or over 64 KiB |
| 401 | `unauthenticated` | Missing, unknown, or revoked token (existing `RequireAuth`) |
| 404 | `not_found` | `book not found`: unknown id, or an id that is not a positive integer |
| 422 | `validation_failed` | `title must be 1 to 200 characters` / `author must be 1 to 200 characters`; `<field> must not contain NUL characters` (added during implement, see Notes) |
| 500 | `internal` | Unexpected; logged with the request id |

Rules:

- The trusted actor is `account.Identity.UserID` from the session. The body
  never carries a user id. Removed members are already rejected by
  `RequireAuth`.
- Why 200 runes: Postgres btree index entries are capped at about 2.7 KB.
  Without a cap, a long title passes the 64 KiB body limit and then fails
  the unique index with a 500. Two 200-rune fields stay well under the cap
  even at 4 bytes per rune. The limit is enforced in Go only, so it can be
  changed without a migration.
- Idempotent retry: POSTing the same title + author twice returns the same
  id, matching the coding standard's natural-key rule.

## Testing

- `go test ./...` (service tests in `internal/book/book_test.go`, handler
  tests in `internal/book/handler_test.go`, existing `account`, `api`, and
  `config` tests).
- Fakes are hand-written, and there is no DB in unit tests. The SQL
  `on conflict` path is covered only by the optional live smoke test in step
  4. Do not claim it is tested otherwise.
- The race detector is not available locally (see `AGENTS.md`).
- Baseline at spec time (2026-11-26): `go test ./...` passes, `go vet ./...`
  passes, and `gofmt -l .` is clean.

## Notes for the AI

- Follow the `account` package layout and style: a thin handler, a service
  holding the rules, a store wrapping sqlc, and driver errors stopping at the
  store.
- The `book` package imports `account` only for `IdentityFrom`/`Identity`.
  Inject `RequireAuth` as a func so handler tests need no account store.
- Do not add a list endpoint, a creator display name, or extra book fields.
  Later features own those.
- Never hand-edit `internal/book/bookdb`. Regenerate with the sqlc Docker
  command. Docker 29.5.3 was present at spec time.
- Keep the `invalid_json` message byte-identical when moving it into `api`.
- Implement-time addition: `title`/`author` containing a NUL character
  (JSON `\u0000`) are rejected with `422` (`<field> must not contain NUL
  characters`). Postgres `text` cannot store 0x00, so without this the insert
  would answer `500`. It is the same bug class as open finding F-03 in `account`,
  kept out of new code; F-03 itself stays for `/fix`.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":12770,"specSha256":"7df0b0d70931b488469b3d222bdb59ffc1eed69cc393509b24389dfc5ca542eb","branch":"refs/heads/feature/book-catalog","head":"175ad66fe648e199cef48bc81ea0ee8ebd975221","baseRef":"refs/heads/master","baseCommit":"b99ad7d5f3fbe416f76602fef197f85c2fb30558","sourceTree":"9168748d1083d7b4707dae92c2d8393478f555de","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 175ad66fe648e199cef48bc81ea0ee8ebd975221
**Base commit:** b99ad7d5f3fbe416f76602fef197f85c2fb30558
**Base ref:** master
**Spec hash:** 7df0b0d70931b488469b3d222bdb59ffc1eed69cc393509b24389dfc5ca542eb
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-26T16:38:19Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-26T16:40:13Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`: pass (equals Target commit)
- `git merge-base master HEAD`: pass (equals Base commit)
- `sha256sum blueprint/context/current-feature.md`: pass (equals Spec hash; spec is tracked, no snapshot)
- `git status --porcelain --untracked-files=all`: pass (only `blueprint/context/review.md` differs)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go test ./...`: pass (also re-run uncached with `-count=1`: account, api, book, config ok)
- `go build ./...`: pass
- `go test -race ./...`: unavailable (no cgo/C compiler on this machine, per AGENTS.md)
- `docker compose up --build` smoke test: unavailable (reviewer is barred from starting the stack)

### Evidence

- Reviewed the full 15-file delta: internal/book/{book,store,handler,queries.sql}.go/sql, both test files, generated internal/book/bookdb (sqlc v1.29.0 headers, matches queries.sql), internal/api/respond.go, internal/account/handler.go, main.go, sqlc.yaml, openapi.yaml, and the spec.
- Security: `created_by` comes only from `account.IdentityFrom` (handler.go:47); strict decoding rejects a client `created_by` (handler_test unknown-field case); both routes are wrapped in `requireAuth`; queries are parameterized; 500s send a fixed message.
- Data integrity: Go `strings.TrimSpace` trims a superset of Postgres `btrim`, so stored values satisfy the `length(btrim(..)) > 0` CHECK and match the unique-index key; NUL is rejected with 422; 200-rune cap keeps index entries under the btree limit.
- Find-or-create: conflict target `((lower(btrim(title))), (lower(btrim(author))))` matches `books_title_author_key` (00001_initial_schema.sql:65); autocommit statements under READ COMMITTED make the fallback lookup see the conflicting row; books are never deleted.
- `api.WriteInvalidJSON` message is byte-identical to the removed account helper; account tests pass.
- OpenAPI covers both operations, `BookID`, `BookNotFound`, `CreateBookRequest` (additionalProperties false), `Book`, and the plain-text rendering note.
- Tests cover every spec-listed case (validation bounds, multibyte limit, trimming, created flag, 201/200/400/422/404/500, missing identity) plus store-error 500 and an int64-overflow id.

### Findings

- F-10 [P2] open: step 4 smoke-test outcome not recorded; the SQL find-or-create path has no automated or recorded evidence
- F-11 [P3] open: book store database calls run without a deadline (same class as F-04)

### Remaining risk

- The SQL `on conflict` / `GetBookByKey` path was verified by inspection only; no live database run (see F-10).
- `go test -race ./...` unavailable locally (cgo disabled, no C compiler).
- Smoke test against `docker compose up --build` not run by the reviewer.
- Unicode normalization is not applied, so composed and decomposed spellings (for example of `Cortázar`) are distinct books; consistent with the spec's exact-key rule, not a defect.

## Try it now

Run or do (Docker Desktop running and `.env` copied from `.env.example`; you start the stack):

```
docker compose up --build
```

Then, in Git Bash:

```bash
TOKEN=$(curl -s -X POST localhost:8080/v1/users -H 'Content-Type: application/json' \
  -d '{"email":"try@example.com","password":"secret","display_name":"Try"}' | sed 's/.*"token":"\([^"]*\)".*/\1/')
curl -s -w ' %{http_code}\n' -X POST localhost:8080/v1/books -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"title":"Rayuela","author":"Julio Cortázar"}'
curl -s -w ' %{http_code}\n' -X POST localhost:8080/v1/books -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"title":"  rayuela ","author":"JULIO CORTÁZAR"}'
```

Expected:

```
{"id":"1","title":"Rayuela","author":"Julio Cortázar","created_by":"1","created_at":"…"} 201
{"id":"1","title":"Rayuela","author":"Julio Cortázar","created_by":"1","created_at":"…"} 200
```

(The ids may be higher if your database already has rows. The second response
repeats the first response's id and original spelling.)

This proves:

Adding a book creates it with `201`, and adding the same title and author with
different case and spacing returns the existing book with `200` instead of
creating a duplicate.
