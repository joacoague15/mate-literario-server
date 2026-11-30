# Feature: Comments

**From build-plan:** feature 12
**Build attempt:** 1
**Branch:** feature/comments
**Status:** verified

## Goal

Any signed-in member can comment on any book, read a book's comments, and edit
or delete their own comments. Nobody can change another member's comment.

## In scope

- A new package `internal/comment` (service, store, handler, sqlc queries),
  wired in `main.go`.
- Four endpoints:
  - `POST /v1/books/{id}/comments` - add a comment
  - `GET /v1/books/{id}/comments` - list a book's comments, paginated
  - `PUT /v1/comments/{id}` - edit your own comment
  - `DELETE /v1/comments/{id}` - delete your own comment (soft delete)
- `openapi.yaml` entries for the endpoints and their schemas.
- Unit tests for the service rules and the HTTP contract.

The list endpoint is in scope because the plan's book page shows "details,
comments, and average rating", and add/edit/delete cannot be used without it.

## Out of scope

- Admin moderation. The plan says "your own"; an admin gets the same 403 as
  any other member on someone else's comment.
- `GET /v1/comments/{id}`, a "my comments" list, comment counts on the book,
  replies, reactions, mentions, and XP for commenting.
- Restoring a deleted comment, or showing deleted comments to anyone.
- An edit history. Only the latest body and `edited_at` are kept.
- A migration. The `comments` table and `comments_book_idx` already exist in
  migration 00001. The `comments.user_id` index from finding F-12 is not added:
  no query here filters by author alone.
- Changes to existing endpoints, including `GET /v1/books/{id}`.
- Ratings (feature 13).

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **Queries and generated code.** Add `internal/comment/queries.sql`
  and a matching `sqlc.yaml` block (package `commentdb`, out
  `internal/comment/commentdb`, same options as the other blocks). Queries:
  - `BookExists :one` - `select exists (select 1 from books where id = $1)`.
  - `CreateComment :one` - insert `(book_id, user_id, body)` and return the
    comment row joined to its author's `users.display_name` (a data-modifying
    CTE: `with c as (insert ... returning ...) select ... from c join users u
    on u.id = c.user_id`).
  - `ListCommentsByBook :many` - the same columns for `book_id = $1 and
    deleted_at is null and id > sqlc.arg(after_id)`, joined to `users` with
    no `deleted_at` filter on the user (a removed member's comments stay),
    `order by c.id limit sqlc.arg(row_limit)`.
  - `GetCommentOwner :one` - `select user_id, deleted_at from comments where
    id = $1`.
  - `UpdateComment :one` - set `body` and `edited_at = now()` where `id`,
    `user_id`, and `deleted_at is null` all match; return the same joined
    columns as `CreateComment`.
  - `DeleteComment :exec` - set `deleted_at = now()` where `id`, `user_id`,
    and `deleted_at is null` all match.

  The joined columns are: `id, book_id, user_id, display_name, body,
  created_at, edited_at`. Explicit column lists, no `select *`. Generate with
  the sqlc Docker command from `AGENTS.md`. Check the generated code:
  `created_at` is `time.Time`, `edited_at` and `deleted_at` are nullable. If
  sqlc cannot type a CTE query, replace it with a plain
  `insert/update ... returning id` plus a `GetComment :one` select of the
  joined columns, and say so in the step report.
  **Done when:** `go build ./...` and `go vet ./...` pass with the generated
  `commentdb` package committed-ready and not hand-edited.

- [x] 2. **Service, store, and service tests.** Add
  `internal/comment/comment.go` (package comment, `Comment` type, errors,
  `ValidationError`, `Store` interface, `Service`), `internal/comment/store.go`
  (`PgStore` on the sqlc queries), and `internal/comment/comment_test.go` with
  a hand-written fake store. Rules are under Data / contracts. The store's
  `Create` and `List` check `BookExists` first and return `ErrBookNotFound`;
  books are never deleted, so no transaction is needed. Map `pgx.ErrNoRows`
  to `ErrNotFound` in the store.
  **Done when:** `go test ./internal/comment/` passes, covering: body
  trimming and the 1 / 5000 / 5001 character and NUL cases; create on an
  unknown book; list limit and cursor parsing and the `next_cursor` rule;
  edit and delete by the author, by another member, by an admin who is not
  the author, on an unknown id, and on a deleted comment; a repeated delete
  by the author succeeding without a second store write.

- [x] 3. **Handler, wiring, and handler tests.** Add
  `internal/comment/handler.go` (same shape as `internal/meeting/handler.go`:
  `NewHandler(svc, logger, requireAuth)`, `Register`, `writeServiceError`,
  `internalError`) and `internal/comment/handler_test.go` using `httptest`.
  Construct and register it in `main.go` next to the other handlers.
  **Done when:** `go test ./...` passes, with handler tests asserting the
  exact JSON bodies and every status in the table under Data / contracts,
  including `400 invalid_json` for an unknown field, a `404` for a
  non-numeric or non-positive path id, `"edited_at":null` on a new comment,
  `"comments":[]` (not `null`) for a book without comments, and a 500 when
  the route is reached without an identity.

- [x] 4. **API reference.** Add the four operations to `openapi.yaml` with
  a `CommentID` path parameter, `CommentRequest`, `Comment`, and
  `CommentPage` schemas, and a `CommentNotFound` response. Reuse
  `BookID`, `BookNotFound`, `InvalidJSON`, `ValidationFailed`,
  `Unauthenticated`, and `Internal`. Describe the comment 403 inline (the
  shared `Forbidden` response is about admin access). State in the
  descriptions: who may call, list order and pagination, that a removed
  member's comments stay listed, that deleted comments are never returned,
  that a repeated delete is safe, and that `body` and `author_display_name`
  are member-entered plain text to render as text, never as HTML.
  **Done when:** every status the handler can return for each route is
  listed in `openapi.yaml`, and the file still parses as YAML.

- [x] 5. **Verify and live check.** Run `gofmt -l .` (no output),
  `go vet ./...`, `go test ./...`, and `go build ./...`. Then, with Docker
  running, `docker compose up --build` and exercise the four routes once with
  two signed-up members: add, list, edit, delete, a repeated delete, and a
  403 on the other member's comment.
  **Done when:** the four commands pass and the live calls return the
  documented statuses. If Docker cannot run, report the live check as not
  run; do not claim it.

## Files / areas

- New: `internal/comment/comment.go`, `store.go`, `handler.go`, `queries.sql`,
  `comment_test.go`, `handler_test.go`, and generated `commentdb/`.
- Edit: `sqlc.yaml` (one block), `main.go` (construct and register),
  `openapi.yaml`.
- Read for patterns, do not change: `internal/meeting/` (handler, service,
  store, test helpers), `internal/library/library.go` (limit and cursor
  parsing), `internal/reading/queries.sql` (`BookExists`),
  `internal/api/`, `internal/account/identity.go`.

## Data / contracts

Table `comments` (existing): `id`, `book_id`, `user_id`, `body` (check:
1-5000 characters after trim), `created_at` (DB default), `edited_at`,
`deleted_at`. No schema change.

**Caller.** Every route sits behind `requireAuth`. The author is always
`account.Identity.UserID` from the session; no request carries a user id.

**Comment JSON** (all four routes that return one):

```json
{
  "id": "12",
  "book_id": "3",
  "user_id": "7",
  "author_display_name": "Ana",
  "body": "Loved the ending.",
  "created_at": "2026-11-30T18:00:00Z",
  "edited_at": null
}
```

- Ids are strings. Timestamps are RFC 3339 in UTC. `edited_at` is `null`
  until the first edit, never omitted. `deleted_at` is never returned.
- `author_display_name` is the author's current `users.display_name`, also
  for a removed member. It is here because `GET /v1/users/{id}/profile`
  returns 404 for removed members, so a UI could not otherwise name them.

**Request body** for POST and PUT: `{ "body": "..." }`. Strict decoding via
`api.DecodeJSON`. The body is trimmed with `strings.TrimSpace` and stored
trimmed. It must be 1 to 5000 characters, counted as Unicode code points
(`utf8.RuneCountInString`, which matches Postgres `length`), and must not
contain a NUL character. Messages: `body must be 1 to 5000 characters` and
`body must not contain NUL characters`. A missing or `null` body is the empty
string and fails the same way.

**List.** `GET /v1/books/{id}/comments?limit=&cursor=` returns
`{ "comments": [...], "next_cursor": "12" | null }`. Live comments only,
ordered by `id` ascending (oldest first). `limit` defaults to 50, range
1-100. `cursor` is the last id of the previous page; the next page holds ids
greater than it. Fetch `limit + 1` rows to decide `next_cursor`, as
`internal/library` does. Validation messages match the library's:
`limit must be an integer from 1 to 100` and
`cursor is not a value returned as next_cursor`.

**Edit.** Every successful edit sets `edited_at` to the database's `now()`,
also when the new body equals the old one.

**Delete.** Soft delete: sets `deleted_at` to `now()`. The row stays.

**Rules, checked in this order in the service** (after reading the comment's
owner and deleted state with `GetCommentOwner`):

1. No comment has the id: `ErrNotFound`.
2. The comment is deleted and the caller is not its author: `ErrNotFound`.
3. The caller is not its author: `ErrForbidden`. `IsAdmin` is not consulted.
4. The comment is deleted and the caller is its author: edit returns
   `ErrNotFound`; delete succeeds and writes nothing (safe retry).
5. Edit only: validate the body, then update. The update is scoped by `id`,
   `user_id`, and `deleted_at is null`; if it matches no row (deleted in
   between), return `ErrNotFound`.
6. Delete: the scoped update; matching no row is still success.

**Statuses and errors** (shape `{ "error": { "code", "message" } }`):

| Route | Success | Errors |
|---|---|---|
| `POST /v1/books/{id}/comments` | 201 comment | 400 `invalid_json`; 401; 404 `not_found` "book not found"; 422 `validation_failed`; 500 `internal` |
| `GET /v1/books/{id}/comments` | 200 page | 401; 404 `not_found` "book not found"; 422 `validation_failed` (limit, cursor); 500 |
| `PUT /v1/comments/{id}` | 200 comment | 400 `invalid_json`; 401; 403 `forbidden` "you can only change your own comments"; 404 `not_found` "comment not found"; 422 `validation_failed`; 500 |
| `DELETE /v1/comments/{id}` | 204 no body | 401; 403 `forbidden` (same message); 404 `not_found` "comment not found"; 500 |

- A path id that is not a positive integer is a 404 with that route's
  not-found message.
- On PUT, malformed JSON is 400 before any lookup; then 404, 403, and 422 in
  the rule order above.
- On POST, validate the body before the book lookup (no I/O first): an
  invalid body on an unknown book is a 422. Test that order.
- Unexpected errors are logged once in the handler with the request id and
  answered with 500 `internal` "internal server error"; no internal text
  reaches the client, and comment bodies are never logged.
- DELETE reads no request body.

## Testing

- `go test ./...` is the gate. Tests live next to the code and follow the
  existing style: table-driven, a hand-written fake `Store`, `httptest` for
  routes, exact-body assertions, the `withCaller` / `passThrough` auth
  stand-ins from the meeting tests (copied locally, as other packages do).
- The fake store must model soft delete and ownership well enough to run the
  rule list above, and must count writes so the repeated-delete test can
  assert that nothing was written.
- The SQL itself is not covered by unit tests (the repo has no database test
  harness). Step 5's live check is the only evidence for the queries; report
  it as run or not run.
- The race detector is not available on this machine. No browser tests apply.

Observed before writing this spec, on `master`: `go build ./...`,
`go vet ./...`, and `gofmt -l .` were clean and `go test ./...` passed.

## Notes for the AI

- Follow `internal/meeting` for file layout, doc comments, error wrapping
  (`fmt.Errorf("create comment: %w", err)`), and response structs. Never
  serialize a `commentdb` row straight to JSON.
- Authorization lives in the service; the store only runs queries and maps
  rows. The scoped `user_id` in `UpdateComment` and `DeleteComment` is a
  second guard, not the place the 403 is decided.
- No clock injection is needed: `edited_at` and `deleted_at` come from the
  database's `now()`, and the fake store can use fixed times.
- Never hand-edit `commentdb/`. Regenerate it and include the output.
- Do not add a migration, a dependency, or a shared pagination helper.
- No AI attribution in commits or pull requests.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":13070,"specSha256":"7a36c8c3c8d82fa2162a44c04424210e71f093f994d83e8e04608d254e43b4d1","branch":"refs/heads/feature/comments","head":"374143cd0e2feeebf111597327f968baef33795e","baseRef":"refs/heads/master","baseCommit":"22d9c402b05ca4843e7a83f7bf0e75fb9c09f9fe","sourceTree":"0c8fd1688f9d8db11e2e78e425850b7e9ff38a21","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 374143cd0e2feeebf111597327f968baef33795e
**Base commit:** 22d9c402b05ca4843e7a83f7bf0e75fb9c09f9fe
**Base ref:** master
**Spec hash:** 7a36c8c3c8d82fa2162a44c04424210e71f093f994d83e8e04608d254e43b4d1
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-11-30T13:43:41Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-30T13:45:57Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD` / `git merge-base master <target>` / `sha256sum blueprint/context/current-feature.md` / `git status --porcelain --untracked-files=all`: pass (HEAD equals the target, merge base equals the base commit, spec hash matches, only `review.md` and `findings.md` differ)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test ./...`: pass
- `go test -cover ./internal/comment/`: pass (76.4% of statements; `store.go` unexercised)
- YAML parse of `openapi.yaml`: unavailable (no YAML parser installed; read by eye only)
- `sqlc generate` comparison of `internal/comment/commentdb`: unavailable (needs Docker and an image; not run)
- Live HTTP run against Postgres: unavailable (the reviewer does not start the server or Docker)

### Evidence

- Read in full: `internal/comment/comment.go`, `store.go`, `handler.go`, `queries.sql`, `comment_test.go`, `handler_test.go`, `commentdb/queries.sql.go`, and the `main.go`, `sqlc.yaml`, and `openapi.yaml` hunks of `22d9c40..374143c`.
- Authorization: every route is behind `requireAuth`; the author is always the session's `UserID`; `Service.authorize` (comment.go:174) applies the spec's rule order and never reads `IsAdmin`; the update and soft delete are also scoped by `user_id` and `deleted_at is null` in SQL. The session lookup filters removed users (internal/account/queries.sql:22).
- Input: strict decoding through `api.DecodeJSON` (64 KiB cap); body trimmed, 1-5000 code points, NUL rejected (comment.go:189); the rule is at least as strict as the `comments.body` check (00001_initial_schema.sql:186). All SQL is parameterized.
- Contract: handler tests assert exact JSON bodies and every status in the spec's table, including the 422-before-404 order on POST and the 400-before-lookup order on PUT; 500 responses carry no internal text.
- Generated code: `commentdb/db.go` and `models.go` are identical to `meetingdb` apart from the package name; the SQL in `queries.sql.go` matches `queries.sql`.
- Routes: the seven patterns under `/v1/books` and `/v1/comments` were listed; none conflict.
- No skipped, focused, or placeholder tests in `internal/comment`.

### Findings

- No P0 or P1 finding is open or fixed.
- F-36 [P3] open: new, a retried comment POST adds a duplicate and the spec records no decision.
- F-33 [P3] open, F-34 [P3] open, F-35 [P3] open: confirmed by this review.
- F-32 [P3] open: re-examined, unchanged.

### Remaining risk

- The comment SQL and `PgStore` were not executed by the reviewer; the only run is the builder's one-off live check, which is recorded in the ledger (F-34) and not in the spec.
- `openapi.yaml` was not machine-parsed (no YAML parser available).
- `sqlc generate` was not re-run, so "generated code is not hand-edited" rests on reading.
- The combined route registration in `main.go` was not executed in this pass (F-32).
- The race detector is unavailable on this machine (`CGO_ENABLED=0`).
- `openapi.yaml` defines the comment 403 as a shared `NotCommentAuthor` response; the spec asked for it inline. Behavior and documented content are the same.

## Try it now

Run or do:

Rebuild the stack so the API includes the new routes (you run this): `docker compose up --build -d`. Then, in PowerShell, with a session token from `POST /v1/sessions` and the id of an existing book in place of `1`:

```powershell
curl.exe -s -X POST -H "Authorization: Bearer <token>" -d '{\"body\":\"  Loved the ending. \"}' "http://localhost:8080/v1/books/1/comments"
```

Expected: status 201 and a body of this shape, with your own user id and display name, the next comment id, and the current UTC time:

```json
{"id":"1","book_id":"1","user_id":"1","author_display_name":"Ana","body":"Loved the ending.","created_at":"2026-11-30T18:00:00Z","edited_at":null}
```

This proves:

A signed-in member can add a comment to a book, the body is stored trimmed, and the author comes from the session, not from the request.
