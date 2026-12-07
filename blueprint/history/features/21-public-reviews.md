# Feature: Public reviews

**From build-plan:** feature 21
**Build attempt:** 1
**Branch:** feature/public-reviews
**Status:** verified

## Goal

A book's rating summary shows every member's review: who they are, their
score, and their comment (since Feature 20, at most one live comment per
member per book). Scores stop being private. `GET /v1/books/{id}/rating` and
`PUT /v1/books/{id}/rating` both return the same summary, now with a
`reviews` list next to the existing `average`, `count` and `your_score`, so
the UI can show "Ana ★8 – Slow start, brilliant ending" from one call.

## In scope

- A `reviews` array in the `RatingSummary` response: one entry per active
  member who rated the book, commented on it, or both.
- One new sqlc query in `internal/rating/queries.sql` that reads the whole
  summary in one statement; `average`, `count` and `your_score` are derived
  from its rows in Go, replacing `GetRatingTotals` and `GetOwnScore`.
- `Store.Totals` replaced by a store method returning the review rows;
  `Summary` gains the list.
- Unit tests in the service and HTTP layers.
- `openapi.yaml`: the `RatingSummary` schema, two new schemas for an entry
  and its comment, and the `GET`/`PUT` rating descriptions (the `GET` text
  currently says "Other members' individual scores are never returned").

## Out of scope

- Any change to comment endpoints, rating writes, or validation. `PUT` still
  accepts only `score`; comments are still written through
  `/v1/books/{id}/comments`.
- Adding reviews to the proposal, library, book, or profile responses.
- Pagination of `reviews`: the list holds at most one entry per active
  member, so it is bounded by the club's size.
- Removing a rating (still not possible; unchanged from Feature 13).
- Deadlines on rating store calls (existing finding, not this feature).
- A migration. The ratings primary key `(book_id, user_id)` and Feature 20's
  `comments_one_live_per_member` index serve the new query.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then review the whole
feature once. `workflow.checkpointCommits` is `disabled`: no commits per step;
`/complete` makes the single feature commit on `feature/public-reviews`. Run
`gofmt -l .`, `go build ./...`, `go vet ./...` and `go test ./...` at the end
of every step.

## Build steps

- [x] **1. Read the summary in one query.**
  - `internal/rating/queries.sql`: add `ListBookReviews :many` (shape in
    Data / contracts) and delete `GetRatingTotals` and `GetOwnScore`, which
    nothing else uses (confirm with a search first). Keep `BookExists` and
    `UpsertRating`.
  - Regenerate sqlc (Git Bash command in `AGENTS.md`). Confirm the rating
    package's sqlc schema includes the `comments` table (`sqlc.yaml`, the
    `internal/rating/queries.sql` entry); the generated row uses nullable
    types for `score` and the comment columns. Commit only generated output.
  - `internal/rating/rating.go`: replace `Totals` with a `Review` type
    (`UserID`, `DisplayName`, `Score *int`, `Comment *Comment`) and a
    `Comment` type (`ID`, `Body`, `CreatedAt`, `EditedAt *time.Time`). The
    `Store` interface's `Totals` becomes
    `Reviews(ctx, bookID int64) ([]Review, error)`, returning
    `ErrBookNotFound` for an unknown book. `Summary` gains
    `Reviews []Review`. `Service.Get` derives `Count` (entries with a score),
    the sum for `average`, and `YourScore` (the caller's entry's score) from
    the rows. `Service.Rate` keeps calling `Get` after the write.
  - `internal/rating/store.go`: `PgStore.Reviews` runs `requireBook`, then
    `ListBookReviews`, mapping nullable columns to nil. Remove `Totals`.
  - `internal/rating/rating_test.go`: the fake store keeps scores and
    comments per (book, user) plus display names, and returns rows ordered by
    user id. Existing `TestRate`, `TestAverage` and validation tests keep
    their assertions.

  **Done when:** existing rating tests pass unchanged in meaning (count,
  average rounding, `your_score`, validation, unknown book, wrapped store
  errors); new service tests show the list holds a rater without a comment
  (`Comment` nil), a commenter without a score (`Score` nil, not counted in
  `count` or `average`), and a member with both; it is ordered by user id;
  `your_score` matches the caller's entry; an unrated, uncommented book gives
  an empty list, `count` 0 and no average. The four checks pass.

- [x] **2. Return the list over HTTP.**
  - `internal/rating/handler.go`: `summaryResponse` gains
    `Reviews []reviewResponse` (`json:"reviews"`, always an array, never
    `null`). Each `reviewResponse` has `user_id` (string), `display_name`,
    `score` (number or `null`, never omitted) and `comment` (object or
    `null`, never omitted). The comment object has `id` (string), `body`,
    `created_at` (RFC 3339 UTC) and `edited_at` (RFC 3339 UTC or `null`),
    formatted like `internal/comment/handler.go`'s `toCommentResponse`.
  - `internal/rating/handler_test.go`: update the exact-body assertions in
    `TestRatingRoutes` to include `"reviews":[...]`, and add a case with a
    commenter who has not rated and an edited comment.

  **Done when:** handler tests show exact JSON for an empty book
  (`"reviews":[]`), for raters only (`"comment":null`), for a commenter only
  (`"score":null`), and for an edited comment (`edited_at` set); `PUT`
  returns the same shape as `GET`; `404`, `401`-path and `500` behaviour is
  unchanged. The four checks pass.

- [x] **3. API reference.**
  In `openapi.yaml`:
  - `RatingSummary`: add `reviews` to `required` and `properties` as an
    array of a new `RatingReview` schema; describe the order (user id
    ascending) and that removed members are left out, like `count`.
  - New `RatingReview` schema (`user_id`, `display_name`, `score`,
    `comment`, all required, `score` and `comment` nullable) and a new
    `ReviewComment` schema (`id`, `body`, `created_at`, `edited_at`). Mark
    `display_name` and `body` "Member-entered plain text; render as text,
    never as HTML", as the `Comment` schema does.
  - `GET /v1/books/{id}/rating` description: replace "Other members'
    individual scores are never returned" with the public list; mention the
    comment's `id` is the one to use with `PUT`/`DELETE /v1/comments/{id}`.
  - `PUT` 200 description: the same summary, including `reviews`.

  **Done when:** the schemas match the handler's JSON field for field, every
  new `$ref` resolves by text inspection, no text still claims scores are
  private (search for "never returned" and "individual scores"), and the four
  checks pass. Parser validation is reported as not run unless a parser is
  available.

- [x] **4. Database evidence.**
  If Docker Desktop is running, start a throwaway Postgres container on a
  spare port (not the user's Compose stack), run a build of the branch against
  it with placeholder Supabase settings, and over HTTP:
  - two members rate a book, one comments without rating, one rates and
    comments, a third member is removed (soft delete in psql, or
    `DELETE /v1/users/{id}` as an admin) after rating and commenting;
  - `GET /v1/books/{id}/rating` shows the expected `reviews`, `count` and
    `average`, with the removed member absent from all three;
  - a deleted comment disappears from its author's entry (and the entry
    disappears if they also have no score).

  Stop the server and remove the container afterwards. If Docker is not
  running, record "database evidence not run" instead.

  **Done when:** the results (or the not-run note) are written into the
  review handoff, naming the exact statuses and fields observed.

  **Result (2026-12-07, run during /implement):** I built the branch and ran it
  against a throwaway `postgres:17-alpine` on port 55433 (since removed). The
  user's Compose stack was not touched. Log: `migrations applied` `[1,2,3,4]`.
  Ana (admin) rated 8 and commented, Beto rated 6, Caro only commented, Dani
  rated 2 and commented.
  - Before removal, `GET` (as Caro) returned `count` 3, `average` 5.3,
    `your_score` null, and four reviews in user-id order 1-4. Beto's had
    `"comment":null` and Caro's had `"score":null`.
  - `DELETE /v1/users/4` returned `204`. `GET` (as Beto) then returned
    `count` 2, `average` 7, `your_score` 6, and three reviews without Dani,
    while `GET /v1/books/1/comments` still listed Dani's comment.
  - Caro and Ana deleted their comments (`204` each). `GET` then returned
    Ana with `"comment":null` and kept her score, and Caro was gone.
  - `PUT` score 9 (as Ana) returned the same shape: `count` 2, `average` 7.5,
    `your_score` 9.
  - Beto posted and then edited a comment (`200`). His entry showed
    `edited_at` set.
  - Unknown book `999` returned `404 not_found`. No error-level log lines.

## Files / areas

- `internal/rating/queries.sql`, regenerated `internal/rating/ratingdb/`
- `internal/rating/rating.go`, `store.go`, `handler.go`
- `internal/rating/rating_test.go`, `handler_test.go`
- `openapi.yaml`

## Data / contracts

- **Query** (`ListBookReviews`, one statement, so `average`, `count`,
  `your_score` and `reviews` always agree):

  ```sql
  select u.id as user_id, u.display_name, r.score,
         c.id as comment_id, c.body as comment_body,
         c.created_at as comment_created_at, c.edited_at as comment_edited_at
  from users u
  left join ratings r on r.book_id = sqlc.arg(book_id) and r.user_id = u.id
  left join comments c on c.book_id = sqlc.arg(book_id) and c.user_id = u.id
                      and c.deleted_at is null
  where u.deleted_at is null
    and (r.user_id is not null or c.id is not null)
  order by u.id;
  ```

  One row per member is guaranteed by the ratings primary key and Feature
  20's partial unique index. Parameterised; no string-built SQL.
- **Response** (both `GET` and `PUT`, `200`):

  ```json
  {
    "book_id": "5", "average": 8.5, "count": 2, "your_score": 8,
    "reviews": [
      { "user_id": "3", "display_name": "Luis", "score": 9, "comment": null },
      { "user_id": "7", "display_name": "Ana", "score": 8,
        "comment": { "id": "41", "body": "Slow start, brilliant ending.",
                     "created_at": "2026-12-07T21:33:07Z", "edited_at": null } },
      { "user_id": "9", "display_name": "Sofi", "score": null,
        "comment": { "id": "44", "body": "Loved it",
                     "created_at": "2026-12-07T21:40:00Z", "edited_at": null } }
    ]
  }
  ```

  `reviews` is `[]` when nobody rated or commented, never `null`. Ids are
  strings, like everywhere in the API. `score` and `comment` are `null`,
  never omitted, when absent.
- **Who is listed:** active members only (`users.deleted_at is null`), the
  same rule `count` and `average` already follow. A removed member's
  comments still appear in `GET /v1/books/{id}/comments`, which keeps
  them, but not in `reviews`. Soft-deleted comments never appear.
- **Order:** user id ascending. Stable and cheap; not by name or date.
- **Derived fields:** `count` is the number of entries with a score;
  `average` is their sum over `count`, rounded as today (`average()` is
  unchanged); `your_score` is the score of the entry whose `user_id` is the
  caller, else `null`.
- **Access:** any signed-in member, as today. The caller comes from the
  session (`account.Identity`); no request field selects a user. Every
  member sees every active member's score and comment, by the owner's
  decision in this conversation (2026-12-07), reversing Feature 13's
  "only the caller's own score".
- **Errors:** unchanged. `401` unauthenticated, `404` malformed or unknown
  book id, `400`/`422` on `PUT` bodies, `500` with fixed text.

## Testing

- Unit tests with the in-memory fake store and `httptest`
  (`go test ./internal/rating/`), covering step 1 and step 2 Done when.
- The SQL itself (left joins, removed-member filter, deleted-comment filter)
  has no automated test; the repository has no database test harness. Step 4
  supplies the evidence when Docker is running. Report only what was run.
- Full gate: `gofmt -l .` (no output), `go build ./...`, `go vet ./...`,
  `go test ./...`. Baseline: all pass on `main` at `b5095f7`.

## Notes for the AI

- Keep the derivation of `count`/`average`/`your_score` in the service so it
  is unit-tested; the store only maps rows.
- The fake store must model what the SQL does that the tests rely on
  (ordering by user id, a commenter without a score, deleted comments
  excluded). It does not model removed members; that is the SQL's job and
  step 4's evidence.
- `display_name` and comment `body` are user text, sent as JSON strings and
  never interpreted by the server.
- Do not touch `internal/comment`; the rating package reads the `comments`
  table through its own sqlc query, as each package owns its queries.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":12830,"specSha256":"92ddaf4d655fbe3bb0b0468b7d12ef6594588309a7bc8efca596cc5d0bd09b9a","branch":"refs/heads/feature/public-reviews","head":"838b845a02ae87d0621a42a05949636eddde4916","baseRef":"refs/heads/main","baseCommit":"b5095f7b1494447dc35b553ba135aca8dc7a5f9c","sourceTree":"596cd6fd46f5a608785e5149b0e5fbd38fb58447","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 838b845a02ae87d0621a42a05949636eddde4916
**Base commit:** b5095f7b1494447dc35b553ba135aca8dc7a5f9c
**Base ref:** main
**Spec hash:** 92ddaf4d655fbe3bb0b0468b7d12ef6594588309a7bc8efca596cc5d0bd09b9a
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-12-07T22:00:33Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-07T22:03:45Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD` / `git merge-base main HEAD` / `git status --porcelain` / `sha256sum blueprint/context/current-feature.md`: pass (HEAD = target, merge base = base, only `review.md` dirty, spec hash matches, spec tracked)
- `gofmt -l .`: pass (no output)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test ./...`: pass (all packages ok)
- `go test -count=1 -v ./internal/rating/`: pass (TestRatingRoutes, TestRatingRouteWithComments, TestReviews, TestRate, TestUnknownBook, TestAverage, validation and error-route tests)
- `go test -count=1 -cover ./internal/rating/`: pass (70.3% of statements; `store.go` not exercised)
- `docker run --rm -v <repo>:/src:ro sqlc/sqlc:1.29.0 diff`: pass (generated `ratingdb` matches `queries.sql`, read-only mount, no files changed)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)
- OpenAPI parser validation: unavailable (no YAML or OpenAPI parser installed). Refs were checked by reading the file.

### Evidence

- Delta: 9 files. `internal/rating/{queries.sql,ratingdb/queries.sql.go,rating.go,store.go,handler.go,rating_test.go,handler_test.go}`, `openapi.yaml`, and the spec.
- Spec conformance: `ListBookReviews` (queries.sql:12-27) matches the spec's query exactly. `GetRatingTotals` and `GetOwnScore` are removed, and the build proves no caller remains. `Service.Get` (rating.go:94) derives `count`, `average` and `your_score` from the rows, counting only entries with a score. `Rate` still calls `Get`. `PgStore.Reviews` (store.go:37) runs `requireBook` and then one statement. `toReview` (store.go:65) maps null score and comment columns to nil.
- HTTP contract: `toSummaryResponse` (handler.go:133) always allocates `reviews`, so an empty list is `[]`. `score`, `comment` and `edited_at` have no `omitempty`, so they are always present, `null` when absent. Times are formatted `.UTC().Format(time.RFC3339)`, like `internal/comment` `toCommentResponse`. A handler test with a `-03:00` zone proves the UTC conversion.
- Tests: the exact-body assertions cover an empty book (`"reviews":[]`), raters only (`"comment":null`), a commenter only (`"score":null`), an edited comment, and PUT returning the same shape. TestReviews covers ordering by user id, a commenter without a score excluded from `count` and `average`, and `your_score` taken from the caller's entry. The 404, 500 (no internal text leaked) and missing-identity paths are unchanged and pass. No skipped or focused tests.
- Security: the routes still use `requireAuth`. The caller comes only from `account.Identity`, and no request field selects a user. The SQL is parameterised, with no string building. `display_name` and `body` are returned only as JSON strings, and openapi marks them as plain text. Making scores public is the owner's recorded decision, dated 2026-12-07 in the spec. Removed members and soft-deleted comments are filtered in SQL.
- Performance: there is one statement per read. It does a lookup on the ratings PK `(book_id, user_id)` and on the partial unique index `comments_one_live_per_member`. Its size is bounded by the number of active members, and the spec leaves it unpaginated by design.
- openapi.yaml: `RatingSummary.reviews` is required, and the `RatingReview` and `ReviewComment` refs resolve. The fields match the handler JSON one for one. No text still says "never returned" or "individual scores" about ratings. The GET and PUT descriptions are updated.
- Database behaviour: the spec's step 4 records a live run against a throwaway Postgres. It showed the removed member absent from `reviews`, `count` and `average`, deleted comments dropping out, `edited_at` set after an edit, and `404` for an unknown book. This reviewer did not start a database.

### Findings

- None new. Re-examined and still open, with evidence added: F-37 [P3] (rating store calls have no deadline; out of scope for this feature) and F-38 [P3] (rating SQL evidence; step 4 now records a live run). No P0 or P1 is open or fixed.

### Remaining risk

- `go test -race ./...` is unavailable on this machine (no cgo).
- OpenAPI parser validation is unavailable. Refs and fields were checked by reading the file only.
- The new SQL and `toReview` have no automated test. The only evidence is the builder's manual step 4 run recorded in the spec. This reviewer did not re-run it against a database.
- Every GET and PUT returns up to one comment per active member, at most 5000 characters each. That is acceptable at club scale, but the payload grows with membership.

## Try it now

Run or do:

With the local stack rebuilt (`docker compose up --build`), rate a book you
have commented on, then read its summary, using your own member token and an
existing book id:

```
curl -s -XPUT localhost:8080/v1/books/<book-id>/rating -H "Authorization: Bearer <token>" -d '{"score":8}'
curl -s localhost:8080/v1/books/<book-id>/rating -H "Authorization: Bearer <token>"
```

Expected:

Both answer `200` with a `reviews` array; your entry carries your score and
your comment:

```json
{"book_id":"<book-id>","average":8,"count":1,"your_score":8,"reviews":[{"user_id":"<your id>","display_name":"<your name>","score":8,"comment":{"id":"…","body":"…","created_at":"…","edited_at":null}}]}
```

Without a comment on that book, your entry shows `"comment":null`. Other
members who rated or commented appear too, ordered by user id.

This proves:

The rating summary publicly lists each active member's score and comment,
consistent with `count` and `average`.
