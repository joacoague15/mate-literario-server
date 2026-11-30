# Feature: Ratings

**From build-plan:** feature 13
**Build attempt:** 1
**Branch:** feature/ratings
**Status:** verified

## Goal

Any signed-in member can score any book from 1 to 10 and change that score
later. Any member can read a book's average score, how many members rated it,
and their own score.

## In scope

- A new package `internal/rating` (service, store, handler, sqlc queries),
  wired in `main.go`.
- Two endpoints:
  - `PUT /v1/books/{id}/rating` - set or change your score for the book
  - `GET /v1/books/{id}/rating` - the book's rating summary
- `openapi.yaml` entries for the endpoints and their schemas.
- Unit tests for the service rules and the HTTP contract.

## Out of scope

- Removing a rating. The plan says "score a book from 1 to 10" and names no
  un-rate action (unlike voting, where unvote is named). A member changes
  their score with another PUT.
- Adding the average to `GET /v1/books/{id}`, the library list, or any other
  existing response. The `Book` shape is shared by several endpoints; the
  summary is its own resource so nothing existing changes.
- Listing who rated a book or what each member scored. Only the caller's own
  score is returned.
- A member's rating history, ratings on their profile, XP for rating, and
  sorting or filtering the library by rating.
- A migration. The `ratings` table already exists in migration 00001 and its
  primary key `(book_id, user_id)` serves every query here.
- Comments (feature 12, done) and book files (feature 14).

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **Queries and generated code.** Add `internal/rating/queries.sql`
  and a matching `sqlc.yaml` block (package `ratingdb`, out
  `internal/rating/ratingdb`, same options as the other blocks). Queries:
  - `BookExists :one` - `select exists (select 1 from books where id = $1)`.
  - `UpsertRating :exec` - insert `(book_id, user_id, score)`;
    `on conflict (book_id, user_id) do update set score = excluded.score,
    updated_at = now()`.
  - `GetRatingTotals :one` - for `book_id = $1`, over ratings joined to
    `users` with `users.deleted_at is null`: `count(*)::bigint as
    rating_count` and `coalesce(sum(r.score), 0)::bigint as score_sum`.
  - `GetOwnScore :one` - `select score from ratings where book_id = $1 and
    user_id = $2`.

  Generate with the sqlc Docker command from `AGENTS.md`. Check the generated
  code: `RatingCount` and `ScoreSum` are `int64`, `Score` is `int16`.
  **Done when:** `go build ./...` and `go vet ./...` pass with the generated
  `ratingdb` package present and not hand-edited.

- [x] 2. **Service, store, and service tests.** Add
  `internal/rating/rating.go` (package comment, `Summary` type, errors,
  `ValidationError`, `Store` interface, `Service`, the average rule),
  `internal/rating/store.go` (`PgStore` on the sqlc queries), and
  `internal/rating/rating_test.go` with a hand-written fake store. Rules are
  under Data / contracts. Both store methods check `BookExists` first and
  return `ErrBookNotFound`; books are never deleted, so no transaction is
  needed. `GetOwnScore` returning `pgx.ErrNoRows` means "not rated", not an
  error.
  **Done when:** `go test ./internal/rating/` passes, covering: scores 1 and
  10 accepted; 0, 11, negative, and missing rejected with no store write; a
  first rating, a changed rating (count stays, average moves), and the same
  score sent twice; an unknown book on both operations; the average rule
  table (no ratings -> none; 7 -> 7; 7 and 8 -> 7.5; 1, 1, 2 -> 1.3;
  2, 2, 1 -> 1.7; ten 10s -> 10); and the caller's own score being absent
  until they rate.

- [x] 3. **Handler, wiring, and handler tests.** Add
  `internal/rating/handler.go` (same shape as `internal/comment/handler.go`)
  and `internal/rating/handler_test.go` using `httptest`. Construct and
  register it in `main.go` next to the other handlers.
  **Done when:** `go test ./...` passes, with handler tests asserting the
  exact JSON bodies and every status in the table under Data / contracts,
  including `"average":null,"count":0,"your_score":null` for an unrated
  book, `400 invalid_json` for an unknown field, a string score, a
  fractional score, and malformed JSON, `422` for a missing, `null`, and
  out-of-range score, a `404` for a non-numeric or non-positive book id, a
  500 that leaks no internal text, and a 500 when a route is reached without
  an identity.

- [x] 4. **API reference.** Add the two operations to `openapi.yaml` with
  `RatingRequest` and `RatingSummary` schemas. Reuse `BookID`,
  `BookNotFound`, `InvalidJSON`, `ValidationFailed`, `Unauthenticated`, and
  `Internal`. State in the descriptions: who may call, that PUT sets or
  replaces the caller's score and is safe to retry, how the average is
  rounded, that removed members' ratings are not counted, and that a
  non-integer score is a 400.
  **Done when:** every status the handler can return for each route is
  listed in `openapi.yaml`, and the file still parses as YAML.

- [x] 5. **Verify and live check.** Run `gofmt -l .` (no output),
  `go vet ./...`, `go test ./...`, and `go build ./...`. Then, with Docker
  running, start the stack and exercise both routes once with two signed-up
  members: summary of an unrated book, a first rating, a second member's
  rating, a changed rating, an out-of-range score, and an unknown book. Mark
  one rater as removed directly in the database and read the summary again.
  Check the stored `ratings` rows.
  **Done when:** the four commands pass and the live calls return the
  documented statuses and bodies, including the removed member's rating
  dropping out of `count` and `average`. If Docker cannot run, report the
  live check as not run; do not claim it.

## Files / areas

- New: `internal/rating/rating.go`, `store.go`, `handler.go`, `queries.sql`,
  `rating_test.go`, `handler_test.go`, and generated `ratingdb/`.
- Edit: `sqlc.yaml` (one block), `main.go` (construct and register),
  `openapi.yaml`.
- Read for patterns, do not change: `internal/comment/` (the closest
  package: handler, service, store, test helpers), `internal/api/`,
  `internal/account/identity.go`.

## Data / contracts

Table `ratings` (existing): primary key `(book_id, user_id)`, `score`
smallint with a 1-10 check, `created_at` and `updated_at` (both default
`now()`; the app sets `updated_at` on a change). No schema change.

**Caller.** Both routes sit behind `requireAuth`. The rater is always
`account.Identity.UserID` from the session; no request carries a user id.
Admins have no extra rights here. Ratings are allowed on any book, whatever
its status.

**Request body** for PUT: `{ "score": 8 }`. Strict decoding via
`api.DecodeJSON` into an integer field that can tell "absent" from a value
(`*int`).

- A score that is not a JSON integer (a string, `7.5`, a number too large
  for an int) fails decoding: 400 `invalid_json`.
- A missing or `null` score, or one outside 1-10: 422 `validation_failed`,
  message `score must be an integer from 1 to 10`.

**Set a score.** One upsert: the first PUT inserts the caller's rating, a
later PUT replaces the score and sets `updated_at` to the database's `now()`,
also when the score is unchanged. Sending the same request twice leaves one
row with that score, so a retry is safe.

**Summary JSON** (returned by both routes; PUT returns the summary after the
write):

```json
{ "book_id": "3", "average": 7.5, "count": 2, "your_score": 8 }
```

- `book_id` is a string, like every id. `count`, `average`, and
  `your_score` are JSON numbers.
- `count` is the number of active members who rated the book. Ratings of
  removed members (`users.deleted_at` set) stay stored but are not counted
  and do not move the average, the same way removed members' votes are not
  counted.
- `average` is the sum of the counted scores divided by `count`, computed in
  Go and rounded to one decimal place, half away from zero
  (`math.Round(sum * 10 / count) / 10` on floats). It is `null`, never
  omitted and never 0, when `count` is 0.
- `your_score` is the caller's own score, or `null` when they have not rated
  the book.

**Order of checks on PUT:** path id, JSON decoding, score validation, then
the book lookup. An invalid score on an unknown book is a 422.

**Statuses and errors** (shape `{ "error": { "code", "message" } }`):

| Route | Success | Errors |
|---|---|---|
| `PUT /v1/books/{id}/rating` | 200 summary | 400 `invalid_json`; 401; 404 `not_found` "book not found"; 422 `validation_failed`; 500 `internal` |
| `GET /v1/books/{id}/rating` | 200 summary | 401; 404 `not_found` "book not found"; 500 `internal` |

- A path id that is not a positive integer is a 404 "book not found".
- PUT answers 200 for a first rating and for a change alike; the response
  does not say which it was.
- Unexpected errors are logged once in the handler with the request id and
  answered with 500 `internal` "internal server error"; no internal text
  reaches the client.
- The write and the summary read are separate statements without a
  transaction. A summary may already include another member's rating made in
  between; that is correct, not a defect.

## Testing

- `go test ./...` is the gate. Tests live next to the code and follow the
  existing style: table-driven, a hand-written fake `Store`, `httptest` for
  routes, exact-body assertions, and local copies of the `withCaller` /
  `passThrough` auth stand-ins.
- The fake store keeps one score per (book, user) and counts writes.
- The average rule is a pure function with its own table test.
- The "removed members are not counted" rule lives in SQL, so no unit test
  can cover it. Step 5's live check is its only evidence.
- The SQL itself is not covered by unit tests (the repo has no database test
  harness). Step 5's live check is the only evidence for the queries; report
  it as run or not run.
- The race detector is not available on this machine. No browser tests apply.

Observed before writing this spec, on `master` at the feature 12 merge:
`gofmt -l .` printed nothing, and `go vet ./...`, `go test ./...`, and
`go build ./...` passed.

## Notes for the AI

- Follow `internal/comment` for file layout, doc comments, error wrapping,
  and response structs. Never serialize a `ratingdb` row straight to JSON.
- Keep the average in Go (like the level rule in `internal/xp`); SQL returns
  only the integer count and sum.
- `average` and `your_score` must serialize as `null`, not be omitted: use
  pointer fields without `omitempty`.
- No clock injection is needed; `updated_at` comes from the database.
- Never hand-edit `ratingdb/`. Regenerate it and include the output.
- Do not add a migration, a dependency, or a shared helper package.
- No AI attribution in commits or pull requests.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":11009,"specSha256":"5a48075f752acf8a7c29adb925b508c1e4bd12f3c7e3a6b0288440b673045db7","branch":"refs/heads/feature/ratings","head":"cf73073ef83f21696638330bd96980af945e65c0","baseRef":"refs/heads/master","baseCommit":"956855978b1b005a5c92e12ebfe0b829de965dd5","sourceTree":"a9fbe502a6aa227fc95b1adf6ec629b792906ab9","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** cf73073ef83f21696638330bd96980af945e65c0
**Base commit:** 956855978b1b005a5c92e12ebfe0b829de965dd5
**Base ref:** master
**Spec hash:** 5a48075f752acf8a7c29adb925b508c1e4bd12f3c7e3a6b0288440b673045db7
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-11-30T14:05:16Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-30T14:07:04Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `956855978b1b005a5c92e12ebfe0b829de965dd5..cf73073ef83f21696638330bd96980af945e65c0` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`, `git merge-base master <target>`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain --untracked-files=all`: pass (HEAD is the target, merge base is the recorded base, spec hash matches, only `blueprint/context/review.md` differed before the review)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go test ./...`: pass (all packages with tests `ok`)
- `go build ./...`: pass
- `go test -cover ./internal/rating/`: pass (69.9% of statements; `store.go` unexercised)
- YAML parse of `openapi.yaml`: unavailable (no YAML parser installed; the added blocks were read instead)
- `go test -race ./...`: unavailable (needs cgo; `CGO_ENABLED=0` on this machine)
- Live run against PostgreSQL (spec step 5): unavailable (the reviewer may not start Docker or write to a database)

### Evidence

- Whole delta read: `internal/rating/` (`rating.go`, `store.go`, `handler.go`, `queries.sql`, both test files, generated `ratingdb/`), `main.go`, `sqlc.yaml`, and the `openapi.yaml` additions; the spec was read in full.
- Security: both routes are registered behind `requireAuth` (handler.go:28-29); the rater is always `account.Identity.UserID` (rating.go:73, :81); the request struct has only `score` and unknown fields are rejected, so no client-supplied user id is accepted; only the caller's own score is returned; all SQL is parameterised; a 500 logs once and sends fixed text. Session lookup already excludes removed members (internal/account/queries.sql:22).
- Contract: check order is identity, path id, JSON decoding, score validation, book lookup (handler.go:45-66, rating.go:70-76), as the spec requires; `average` and `your_score` are pointers without `omitempty`; every status in the spec's table is listed in `openapi.yaml` for both operations and has a handler test.
- Average rule: `math.Round(float64(sum)*10/float64(count))/10` (rating.go:94) is exact on every true half because IEEE division returns a representable quotient exactly; the table test covers the spec's six cases.
- Generated code: `ratingdb/models.go` and `db.go` are identical to `commentdb`'s apart from the package name; `queries.sql.go` matches `queries.sql`, with `RatingCount`/`ScoreSum` as `int64` and `Score` as `int16`.
- Performance: both rating queries lead with `book_id`, served by the `ratings` primary key; no list endpoint, loop query, or transaction is added.
- Routes: all 33 registered method patterns were listed; nothing else uses `/v1/books/{id}/rating`.
- No skipped, focused, or placeholder tests in `internal/rating`.

### Findings

- F-37 [P3] open - Rating store database calls run without a deadline (new)
- F-38 [P3] open - Rating SQL and the removed-member rule have no recorded evidence (new)
- F-12 [P3] open, F-32 [P3] open - re-examined, unchanged
- No P0 or P1 finding is `open` or `fixed` in the ledger.

### Remaining risk

- The SQL, the `PgStore` mapping, and the "removed members are not counted" rule were verified by reading only; the spec records no result for step 5's live check (F-38).
- `openapi.yaml` was not machine-parsed: no YAML parser is available locally. The added blocks were read and their indentation and `$ref` targets (`BookID`, `BookNotFound`, `InvalidJSON`, `ValidationFailed`, `Unauthenticated`, `Internal`) exist.
- `go test -race ./...` is unavailable on this machine.
- The binary was not started, so the combined route registration in `main.go` was not executed (F-32).
- Check was not required and was not run.

## Try it now

Run or do:

Rebuild the stack so the API includes the new routes (you run this): `docker compose up --build -d`. Then, in PowerShell, with a session token from `POST /v1/sessions` and the id of an existing book that nobody has rated in place of `1`:

```powershell
curl.exe -s -X PUT -H "Authorization: Bearer <token>" -d '{\"score\":8}' "http://localhost:8080/v1/books/1/rating"
```

Expected: status 200 and

```json
{"book_id":"1","average":8,"count":1,"your_score":8}
```

This proves:

A signed-in member can score a book, and the book's summary shows the average, the number of raters, and the caller's own score.
