# Feature: Ratings on the profile

**From build-plan:** feature 23
**Build attempt:** 1
**Branch:** feature/ratings-on-the-profile
**Status:** verified

## Goal

`GET /v1/users/{id}/profile` also shows how many books the member has rated,
as a new `books_rated` number next to `meetings_attended`. A member has at
most one rating per book (the `ratings` primary key), so the count of their
rating rows is the number of books they rated. A new index on
`ratings (user_id)` serves the count.

## In scope

- Migration `00005_ratings_user_id_index.sql`: an index on `ratings (user_id)`.
- `internal/profile/queries.sql`: `GetProfile` gains a `books_rated` count,
  still one statement (one snapshot), like `meetings_attended`.
- `Profile.BooksRated` in the service type, the store mapping, and the JSON
  response.
- Unit tests in the service and HTTP layers.
- `openapi.yaml`: the `Profile` schema and the endpoint description.
- Docs that describe the profile or the ratings table:
  `blueprint/reference/schema.md` (the "Decisions on record" line that says
  the profile shows meetings attended, XP and level) and the `ratings` entry
  in the overview's Data model.

## Out of scope

- A separate endpoint for the count (decided: it goes on the profile).
- A comment count, the member's average score, or a list of rated books.
- Filtering the count: every rating row counts, including old ratings on
  books that Feature 22 now locks. Ratings cannot be deleted, so the number
  never goes down.
- Visibility changes: the profile stays visible to any signed-in member for
  any active member, as today. Scores are already public since Feature 21.
- The removed-member rule: unchanged; a removed member's profile stays `404`.
- `schema.md`'s "rules" table: it lists only integrity rules (unique
  indexes), so a plain performance index does not go there.
- F-54 (the line just above in `schema.md`, about where ratings and comments
  are allowed) and other open findings; they stay in the ledger.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then review the whole
feature once. `workflow.checkpointCommits` is `disabled`: no commits per step;
`/complete` makes the single feature commit on
`feature/ratings-on-the-profile`. Run `gofmt -l .`, `go build ./...`,
`go vet ./...` and `go test ./...` at the end of every step.

The planning edits to `blueprint/build-plan.md` and
`blueprint/context/project-overview.md` (item 23) are uncommitted on `main`;
create the branch from the current working tree so they travel with this
feature and land in its commit.

## Build steps

- [x] **1. Index ratings by member.**
  - Add `internal/database/migrations/00005_ratings_user_id_index.sql`
    following `00004_one_comment_per_book.sql`: a leading comment saying why
    (the profile counts a member's ratings; the primary key leads with
    `book_id`), `-- +goose Up` with
    `create index ratings_user_id_idx on ratings (user_id);` and
    `-- +goose Down` with `drop index ratings_user_id_idx;`. Never edit an
    earlier migration.
  - **Done when:** `go build ./...` passes (migrations are embedded) and
    `go test ./...` is green. If Docker is available, `docker compose up
    --build` starts and the log shows goose applying version 5; record it
    only if run.

- [x] **2. Count ratings in the profile.**
  - `internal/profile/queries.sql`: add to `GetProfile`
    `(select count(*) from ratings r where r.user_id = u.id)::bigint as books_rated`
    after `meetings_attended`; update the query comment. Regenerate sqlc
    (Git Bash command in `AGENTS.md`); never hand-edit `profiledb`.
  - `internal/profile/profile.go`: `Profile.BooksRated int64` with a comment
    (books the member has rated; one rating per book); update the package
    doc, which lists what the profile shows.
  - `internal/profile/store.go`: map `row.BooksRated`.
  - `internal/profile/handler.go`: `profileResponse.BooksRated int64` with
    JSON name `books_rated`, placed after `meetings_attended`.
  - Tests (see Testing).
  - **Done when:** the profile tests show `books_rated` in the service result
    and in the exact JSON body, and `go test ./...` is green.

- [x] **3. API reference and docs.**
  - `openapi.yaml`: add `books_rated` to `Profile.required` and
    `properties` (`type: integer`, `minimum: 0`, a description saying it is
    the number of books the member rated, one rating per book, including
    ratings that can no longer be changed), after `meetings_attended`; add it
    to the `getProfile` description's list of what the profile shows.
  - `blueprint/reference/schema.md`: update the decision line "The profile
    shows meetings attended, XP and level" to include books rated.
  - `blueprint/context/project-overview.md` Data model, `ratings` entry: add
    the index on `user_id`.
  - **Done when:** `openapi.yaml` still parses and lists `books_rated` as
    required, both docs mention the change, and `go test ./...` is green.

## Files / areas

- `internal/database/migrations/00005_ratings_user_id_index.sql` (new)
- `internal/profile/queries.sql`, `internal/profile/profiledb/` (generated),
  `profile.go`, `store.go`, `handler.go`, `profile_test.go`,
  `handler_test.go`
- `openapi.yaml`
- `blueprint/reference/schema.md`, `blueprint/context/project-overview.md`,
  `blueprint/build-plan.md`

## Data / contracts

Migration:

```sql
-- +goose Up
create index ratings_user_id_idx on ratings (user_id);

-- +goose Down
drop index ratings_user_id_idx;
```

Profile query (shape; keep the existing columns and filters):

```sql
select u.id,
       u.display_name,
       x.total_xp::bigint as total_xp,
       (select count(*) from attendances a where a.user_id = u.id)::bigint as meetings_attended,
       (select count(*) from ratings r where r.user_id = u.id)::bigint as books_rated
from users u
join user_xp x on x.user_id = u.id
where u.id = $1
  and u.deleted_at is null;
```

Response (`200`), field order as written by the Go struct:

```json
{"user_id":"7","display_name":"Ana","meetings_attended":3,"books_rated":5,"total_xp":34,"level":3}
```

`books_rated` is a JSON integer, `0` or more, always present (never `null`
or omitted). Errors are unchanged: `404 not_found` "member not found" for an
unknown, removed, or malformed id; `500 internal` for an unexpected error;
`401` from the auth middleware.

## Testing

Unit tests with the existing fake store; the repository has no
database-backed tests, so the SQL count and the migration are not covered
automatically.

- `internal/profile/profile_test.go`: give Ana `BooksRated: 5` in
  `newFakeStore`; `TestGetKeepsStoreFields` asserts it passes through. Beto
  stays at zero.
- `internal/profile/handler_test.go`: update the expected JSON in
  `TestProfileRoute` (`"books_rated":5` for Ana, `"books_rated":0` for Beto).
  The existing not-found, store-error and missing-identity tests stay as
  they are.
- Optional manual check if Docker is running: sign up, have the member rate a
  book the club is reading (Feature 22), then `GET /v1/users/{id}/profile`
  shows `"books_rated":1`. Record it only if run.

## Notes for the AI

- The count adds one correlated subquery to a single-row lookup; the new
  index makes it an index lookup. No transaction is needed: it is one
  statement.
- This feature adds the index that finding F-12 suggests for
  `ratings.user_id`; do not edit the ledger from `/implement`. `/audit`
  re-examines F-12.
- Keep the JSON field order stable (`meetings_attended`, `books_rated`,
  `total_xp`, `level`) so the exact-body tests read naturally.
- Update `openapi.yaml` in the same change as the handler (project rule).


<!-- blueprint:completion {"schemaVersion":2,"specBytes":7647,"specSha256":"bd7688eb272df10cbfde980a6f5f77913318c37e81ca39d00c2a84a676dbba6d","branch":"refs/heads/feature/ratings-on-the-profile","head":"e8c13dc602813726038b71ac4993996c2fa9ae92","baseRef":"refs/heads/main","baseCommit":"c48f35ab64437e216cec2496eb1299f061b853a4","sourceTree":"f1b831d900e6d5d3fc6824d179f0e9ad90cb3618","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** e8c13dc602813726038b71ac4993996c2fa9ae92
**Base commit:** c48f35ab64437e216cec2496eb1299f061b853a4
**Base ref:** refs/heads/main
**Spec hash:** bd7688eb272df10cbfde980a6f5f77913318c37e81ca39d00c2a84a676dbba6d
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-12-09T20:45:46Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-09T20:48:15Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `c48f35ab64437e216cec2496eb1299f061b853a4..e8c13dc602813726038b71ac4993996c2fa9ae92` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`: pass (equals Target commit)
- `git merge-base refs/heads/main <target>`: pass (equals Base commit)
- `sha256sum blueprint/context/current-feature.md`: pass (equals Spec hash; spec is tracked, no snapshot)
- `git status --porcelain --untracked-files=all`: pass (only `blueprint/context/review.md` differs)
- `gofmt -l .`: pass (no files listed)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test ./...`: pass (all packages ok)
- `go test -count=1 ./internal/profile/ -v`: pass (uncached rerun of the changed package)
- `go test -race ./...`: unavailable (no cgo / C compiler on this machine, per AGENTS.md)
- `openapi.yaml` parse (scratch Go program with the locally cached `go.yaml.in/yaml/v3`): pass; `Profile.required` lists `books_rated`
- Read-only psql against the local Compose database (`default_transaction_read_only=on`): pass; profile query with the new count executes

### Evidence

- Delta reviewed: 13 files. Code: migration `00005_ratings_user_id_index.sql`, `internal/profile/{queries.sql,profiledb/queries.sql.go,profile.go,store.go,handler.go,profile_test.go,handler_test.go}`, `openapi.yaml`. Docs: `blueprint/build-plan.md`, `blueprint/context/project-overview.md`, `blueprint/reference/schema.md`, `blueprint/context/current-feature.md`.
- Quality: implementation matches every spec step; generated `profiledb` SQL is identical to `queries.sql`; JSON field order matches the spec; doc comments and package doc updated; migration follows the 00004 pattern with Up and Down; no earlier migration edited. Build-plan item 23 is unchecked, which `/complete` handles.
- Security: no new input; route, auth middleware, and removed-member `404` unchanged; the count exposes only per-member rating totals, and scores are already public since Feature 21; no email or other private column is read.
- Performance: one correlated `count(*)` on a single-row lookup; the new non-unique index on `ratings (user_id)` serves it once applied. Locally the DB is at goose version 4, so `EXPLAIN` shows a seq scan on a 1-row `ratings` table until migration 5 runs.
- Tests: `TestGetKeepsStoreFields` asserts `BooksRated` passes through; `TestProfileRoute` compares exact bodies, including `"books_rated":0` for a member with no ratings (field always present, never omitted). The SQL count is not covered by automated tests (repo has no DB-backed tests; stated in the spec).
- Invariant checked: no `delete from ratings` anywhere, books and users are never hard-deleted, so the "never goes down" claim in `openapi.yaml` holds.

### Findings

- None new. Re-examined and updated: F-12 (P3 open; `ratings.user_id` now indexed, other FKs remain), F-30 (P3 open), F-31 (P3 open; new read-only DB evidence), F-54 (P3 open; out of scope, unchanged)

### Remaining risk

- `go test -race ./...` unavailable on this machine (no cgo); not part of the local gate.
- Migration 5 has not been applied by goose anywhere on record; the local Compose database is at version 4. Low risk: a plain non-unique `create index`.
- The profile store and the new count have no automated database test (F-31); the Go store through pgx and the route over HTTP were not exercised for this target.
- Check was not required and was not run.

## Try it now

Run or do: rebuild so the migration runs, with `docker compose up --build` (watch the log for goose applying version 5). Then in PowerShell:

```powershell
$base = "http://localhost:8080"
$s = Invoke-RestMethod -Method Post "$base/v1/users" -ContentType application/json -Body '{"email":"try23@example.com","password":"pw","display_name":"Try23"}'
$h = @{ Authorization = "Bearer $($s.token)" }
Invoke-RestMethod "$base/v1/users/$($s.user.id)/profile" -Headers $h | ConvertTo-Json -Compress
```

Expected:

```
{"user_id":"<new id>","display_name":"Try23","meetings_attended":0,"books_rated":0,"total_xp":0,"level":1}
```

This proves: the server starts with migration 5 applied, and the real profile query returns the new `books_rated` field, as 0 for a member with no ratings.
