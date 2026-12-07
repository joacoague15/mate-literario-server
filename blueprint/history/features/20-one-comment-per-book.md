# Feature: One comment per book

**From build-plan:** feature 20
**Build attempt:** 1
**Branch:** feature/one-comment-per-book
**Status:** verified

## Goal

Each member has at most one live comment per book. A second
`POST /v1/books/{id}/comments` by the same member on the same book is refused
with `409`; the member edits their existing comment instead. Deleting the
comment frees the slot, so they can write a new one. This makes a member's
comment their written review of the book (Feature 21 shows it next to their
score).

## In scope

- A new goose migration adding a partial unique index on
  `comments (book_id, user_id) where deleted_at is null`.
- A new sentinel error in `internal/comment`, raised by `PgStore.Create` when
  that index rejects the insert, and mapped to `409 already_commented` by the
  handler.
- Unit tests for the rule in the service and HTTP layers.
- `openapi.yaml`, `blueprint/reference/schema.md`, and the data-model section
  of `blueprint/context/project-overview.md` updated to the new rule.

## Out of scope

- Any change to listing, editing, or deleting comments. `GET`, `PUT` and
  `DELETE` behave exactly as today.
- Returning the existing comment (or its id) in the `409` body. The error keeps
  the one project-wide shape; the UI finds the member's comment in
  `GET /v1/books/{id}/comments` by `user_id`.
- Turning a second `POST` into an edit (upsert). Edits stay on
  `PUT /v1/comments/{id}`.
- Cleaning up existing duplicates. The user confirmed no comments exist in any
  database yet, so the migration has no backfill or de-duplication step.
- Scores, the rating summary, and the reviews list (Feature 21).
- `blueprint/project-plan.md`; the build plan and overview feature list already
  record the rule (commit `8eaa57b`).

## Build loop

`workflow.stepReview` is `feature`: build all steps, then review the whole
feature once. `workflow.checkpointCommits` is `disabled`: no commits per step;
`/complete` makes the single feature commit on `feature/one-comment-per-book`.
Run `gofmt -l .`, `go build ./...`, `go vet ./...` and `go test ./...` at the end
of every step.

## Build steps

- [x] **1. Migration and schema docs.**
  Add `internal/database/migrations/00004_one_comment_per_book.sql`:
  - A header comment stating the rule and that a deleted comment frees the slot.
  - `-- +goose Up`: `create unique index comments_one_live_per_member on comments (book_id, user_id) where deleted_at is null;`
  - `-- +goose Down`: `drop index comments_one_live_per_member;`

  Regenerate sqlc (Git Bash command in `AGENTS.md`). An index does not change
  any query's types, so the generated code under `internal/*/…db/` is expected
  to be unchanged; confirm with `git status`. If it does change, commit the
  regenerated output, never a hand edit.

  Update `blueprint/reference/schema.md` (the `comments` row of the table list,
  and the integrity-rules table next to "One rating per member per book") and
  the `### comments` entry of `blueprint/context/project-overview.md` to say:
  one live comment per member per book, enforced by
  `comments_one_live_per_member`.

  **Done when:** the migration file exists with Up and Down sections; sqlc
  regeneration leaves no unexpected diff; both docs state the rule; the four
  checks pass. If Docker Desktop is running, `docker compose up -d db` then
  `go run .` (env vars per `AGENTS.md`) starts the server with migration 4
  applied, and in psql `\d comments` lists the index. If Docker is not
  running, record "migration not applied locally" in the review handoff
  rather than claiming it.

- [x] **2. Refuse a second live comment.**
  - `internal/comment/comment.go`: add
    `ErrAlreadyCommented = errors.New("you have already commented on this book")`
    and extend the `Store.Create` doc comment: it returns `ErrAlreadyCommented`
    when userID already has a live comment on bookID.
  - `internal/comment/store.go`: in `PgStore.Create`, when the insert fails with
    a `*pgconn.PgError` whose `Code` is `23505` and `ConstraintName` is
    `comments_one_live_per_member`, return `ErrAlreadyCommented`; any other
    error stays wrapped as today. Declare both strings as constants, following
    `internal/account/store.go:15-18`. The existing `requireBook` check runs
    first, so an unknown book is still `ErrBookNotFound`.
  - `internal/comment/handler.go`: `writeServiceError` maps
    `ErrAlreadyCommented` to `409`, code `already_commented`, message
    `ErrAlreadyCommented.Error()`.
  - `internal/comment/comment_test.go`: make `fakeStore.Create` return
    `ErrAlreadyCommented` when the same user has a non-deleted comment on the
    same book.

  **Done when:** service tests show a second comment by the same member on the
  same book returns `ErrAlreadyCommented` and writes nothing; the same member
  can comment on a different book; a different member can comment on the same
  book; after the member deletes their comment they can comment on that book
  again. Handler tests show the second `POST` answers `409` with body
  `{"error":{"code":"already_commented","message":"you have already commented on this book"}}`,
  and that `422` (bad body) and `404` (unknown book) still win over `409`.
  `go test ./internal/comment/` and the four checks pass.

- [x] **3. API reference.**
  In `openapi.yaml`:
  - Add `| 409 | already_commented | The member already has a comment on this book; edit it instead. |`
    to the error-code table, keeping the 409 rows in alphabetical order.
  - Add a `AlreadyCommented` entry under `components/responses`, worded like
    `VotingClosed`, naming the code and message.
  - `POST /v1/books/{id}/comments`: replace the "may comment on the same book
    many times" sentence with the one-live-comment rule, say a deleted comment
    frees the slot, and say a retry after success now gets `409` instead of a
    duplicate. Add `"409": { $ref: "#/components/responses/AlreadyCommented" }`.

  **Done when:** every status the handler can return for the create route is
  documented, the new code is in the error table, the new `$ref` resolves to
  the new response by text inspection, and the four checks pass. No YAML or
  OpenAPI parser is installed (earlier features recorded the same), so report
  parser validation as not run unless one is available.

## Files / areas

- `internal/database/migrations/00004_one_comment_per_book.sql` (new)
- `internal/comment/comment.go`, `store.go`, `handler.go`
- `internal/comment/comment_test.go`, `handler_test.go`
- `openapi.yaml`
- `blueprint/reference/schema.md`, `blueprint/context/project-overview.md`
- Generated `internal/*/…db/` code: expected unchanged after sqlc regenerate

## Data / contracts

- **Index:** `comments_one_live_per_member`, unique on `(book_id, user_id)`,
  partial `where deleted_at is null`. Soft-deleted rows are outside the index,
  so a member may have any number of deleted comments and at most one live one
  per book. The rule holds under concurrency: two simultaneous first comments
  by one member on one book yield one `201` and one `409`.
- **Migration safety:** creating a unique index on a table with no duplicates
  always succeeds. No comments exist yet (user-confirmed), so no backfill.
- **Create endpoint check order** (unchanged except the new last step):
  `401` unauthenticated → `404` malformed book id → `400` invalid JSON →
  `422` body rules → `404` unknown book → `409 already_commented` → `201`.
- **Error:** `409`, `{"error": {"code": "already_commented", "message": "you have already commented on this book"}}`.
  No comment id or other data in the body.
- **Who:** the rule is per caller (`account.Identity.UserID`); admins get no
  exception. A removed member's live comments remain and still occupy their
  slot; removed members cannot log in, so this has no visible effect.
- **Unchanged:** `GET /v1/books/{id}/comments`, `PUT /v1/comments/{id}`,
  `DELETE /v1/comments/{id}`, the `Comment` schema, pagination.

## Testing

- Unit tests with the in-memory `fakeStore` (`go test ./internal/comment/`),
  covering the cases in step 2's Done when.
- `PgStore`'s mapping of the unique violation has no automated test: the
  repository has no database test harness, and adding one is out of
  proportion for this feature. Evidence for it is the manual psql/`go run`
  check in step 1 when Docker is running, plus a manual second `POST` against
  the running server if possible. Report whichever of these were actually
  run; do not claim them otherwise.
- Full gate: `gofmt -l .` (no output), `go build ./...`, `go vet ./...`,
  `go test ./...`. Baseline before this feature: all pass.

## Notes for the AI

- Never edit migrations 00001–00003. The index goes in the new file only.
- Match the constraint by name as well as code, as `account` and `reading` do,
  so an unrelated unique violation is not misreported as `already_commented`.
- Keep `fakeStore` behaviour faithful to the index: only non-deleted comments
  count, and the check is per (book, user).
- `ErrAlreadyCommented`'s message is sent to clients; keep it exactly as in
  Data / contracts.
- The comment body is user text. Its existing rules (trim, 1–5000 runes, no
  NUL) are unchanged; this feature renders nothing.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":9260,"specSha256":"7680b5ebd4f81409e85855d8fb0173b76858d990b1509b60ce43df856c98d666","branch":"refs/heads/feature/one-comment-per-book","head":"78792311fa59a5bf20159aceb03e21534b0adee2","baseRef":"refs/heads/main","baseCommit":"8eaa57bdb9aef3b30ff61a47622eb910c0e81cac","sourceTree":"39bd1662fac5d2a674ab61832890c5b51a3025ed","landing":"local-merge","absentOptional":[]} -->

## Findings

### 20/F-36 [P3] closed - A retried comment POST adds a duplicate, and the spec records no decision on it

**File:** internal/comment/handler.go:55
**Found:** 2026-11-30 by /audit independent (scope: current; lens: quality)
**Why it matters:** coding-standards.md (HTTP API) says writes a client may
retry must be idempotent (a natural key or an `Idempotency-Key` header).
`POST /v1/books/{id}/comments` has neither, so a double submit or a retry
after a lost response stores the same comment twice (store.go:30).
`openapi.yaml` says so in the operation description, but the spec never
states it as a decision, unlike the delete, which it makes retry-safe on
purpose. Impact is small: the author sees the duplicate in the list and can
delete it, and no XP or other state depends on a comment. Same class as F-25,
lower risk because a delete exists.
**Suggested fix:** A user decision, not an automatic repair. Either accept it
(record the reason here; the openapi text already warns clients), or add an
optional `Idempotency-Key` in a later work item if a client needs safe
retries. Do not change the shipped "many comments per member per book"
behavior without that decision. Current requirement lost: None for accepting.
**Resolution:** Closed 2026-12-07 by /audit independent (scope: current,
Feature 20, target 7879231). The owner decided the behavior: Feature 20's
spec allows one live comment per member per book. The partial unique index
`comments_one_live_per_member` (00004_one_comment_per_book.sql) is now the
natural key. `PgStore.Create` (store.go:41-44) maps its 23505 to
`ErrAlreadyCommented`, and the handler (handler.go:166-167) answers
`409 already_commented`, so a retry after a lost response gets `409`, not a
duplicate. The `openapi.yaml` create description now says so. The repair
added no defect in these lines. Its database path has no recorded run; that
is tracked separately as F-52.

## Independent review

**Status:** passed
**Target commit:** 78792311fa59a5bf20159aceb03e21534b0adee2
**Base commit:** 8eaa57bdb9aef3b30ff61a47622eb910c0e81cac
**Base ref:** main
**Spec hash:** 7680b5ebd4f81409e85855d8fb0173b76858d990b1509b60ce43df856c98d666
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-12-07T21:35:49Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-07T21:37:58Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`, `git merge-base main HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain`: pass (HEAD, merge base and spec hash match the request; only `review.md` differed)
- `gofmt -l .`: pass (no output)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test -count=1 ./...`: pass
- `docker run --rm --network none -v <repo>:/src:ro -w /src sqlc/sqlc:1.29.0 diff`: pass (generated code matches; nothing written)
- `docker compose exec -T db psql ... ` (read-only selects on `goose_db_version`, `pg_indexes`, live duplicate count): pass; goose at version 3, migration 4 not applied locally, 0 live duplicate pairs
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)
- OpenAPI/YAML parser validation: unavailable (no parser installed); `$ref` to `AlreadyCommented` checked by text

### Evidence

- Delta: 10 files. Migration 00004 (partial unique index plus Down), `internal/comment` (sentinel, PgStore 23505 + constraint-name mapping, handler 409, tests), `openapi.yaml`, `schema.md`, `project-overview.md`. Every in-scope item in the spec is present.
- The store matches by code and constraint name with constants, following `internal/account/store.go:15-18`. `requireBook` runs first, so an unknown book is still `404`. The service validates before the store, so `422` wins over `409`.
- Postgres reports a unique-index violation with the index name as the constraint name, so the mapping is correct by reading. Not exercised (F-52).
- The 409 body has only the project-wide error shape. No comment id, other member data, or internal error text is exposed. The rule keys on `account.Identity.UserID` from the session, not on client input.
- `openapi.yaml`: the create route documents 400, 401, 404, 409, 422 and 500, which matches the handler's paths. The new error-table row keeps the 409 rows in alphabetical order. The `AlreadyCommented` response follows the `VotingClosed` pattern.
- No queries changed (sqlc diff clean). The unique index adds one index write per insert, which is negligible. No new unbounded work is reachable. The fake's linear scan is test-only.
- Tests: second create refused with zero writes, validation first, another member allowed, delete frees the slot, and the handler `409` body is exact. `seededStore` now inserts the deleted comment 3 directly. The fixtures are otherwise unchanged and no test was weakened.

### Findings

- F-52 [P3] open: migration 4 and the PgStore 23505 mapping have no recorded run, migration 4 is not applied locally, and the handoff omits the "migration not applied locally" note that step 1 requires
- F-53 [P3] open: the Done-when case "same member, different book" is untested, and the handler's "unknown book wins" case is vacuous
- F-36 [P3] closed: retried comment POST duplicate, resolved by this feature's natural key and 409

### Remaining risk

- `go test -race ./...` unavailable (no cgo/C compiler); the concurrency claim (two simultaneous first comments give one 201 and one 409) rests on the unique index, by reading only
- No OpenAPI/YAML parser available; reference checked by text inspection only
- Migration 4 never applied to any database seen by the reviewer; production duplicate-free state rests on the user's confirmation (F-52)
- Open P3 deadline gap for the comment store (F-33) is unchanged by this delta

## Try it now

Run or do:

Rebuild the local stack so it applies migration 4, then, with your own member
token and an existing book id, send the same comment twice:

```
docker compose up --build
curl -s -XPOST localhost:8080/v1/books/<book-id>/comments -H "Authorization: Bearer <token>" -d '{"body":"Great book"}'
curl -s -XPOST localhost:8080/v1/books/<book-id>/comments -H "Authorization: Bearer <token>" -d '{"body":"Great book"}'
```

Expected:

The first answers `201` with the new comment. The second answers `409`:

```json
{"error":{"code":"already_commented","message":"you have already commented on this book"}}
```

If you already had a comment on that book, both answer `409`.

This proves:

A member cannot post a second live comment on the same book, and the API
reports it with the documented `409`.
