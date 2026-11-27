# Feature: Profile

**From build-plan:** feature 11
**Build attempt:** 1
**Branch:** feature/profile
**Status:** verified

## Goal

Any signed-in member can view a member's profile: display name, meetings
attended, total XP, and level. The level is derived from total XP in Go and is
never stored.

## In scope

- `internal/xp`: the level rule (`XPPerLevel` and a `Level` function).
- A new read-only package `internal/profile` (service, store, handler, one
  sqlc query), wired in `main.go`.
- One endpoint: `GET /v1/users/{id}/profile`.
- `openapi.yaml` entry for the endpoint and its schema.
- Unit tests for the level rule and the HTTP contract.

## Out of scope

- Editing a profile (display name, avatar, bio). Nothing here writes.
- A leaderboard or any list of profiles.
- The member's email, admin flag, proposals, votes, comments, ratings, or an
  XP history. The plan lists meetings attended, XP, and level only.
- A "me" shortcut route. The login and sign-up responses already return the
  caller's user id.
- Progress fields such as "XP to next level". The rule is documented in
  `openapi.yaml` so a UI can compute it.
- A migration. The `user_xp` view, `users`, and `attendances` already exist.
- Changes to existing endpoints.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **Level rule.** In `internal/xp/xp.go` add `XPPerLevel = 15` and
  `func Level(totalXP int64) int64`, which returns `1 + totalXP/XPPerLevel`
  and returns 1 for any total below 0. Add a table-driven test in
  `internal/xp/xp_test.go`: 0 -> 1, 14 -> 1, 15 -> 2, 29 -> 2, 30 -> 3,
  150 -> 11, and -5 -> 1.
  **Done when:** `go test ./internal/xp/` passes.

- [x] 2. **Query and generated code.** Add `internal/profile/queries.sql`
  with one `:one` query, `GetProfile`, and a matching `sqlc.yaml` block
  (package `profiledb`, out `internal/profile/profiledb`, same options as the
  other blocks). The query returns, for user `$1` with `deleted_at is null`:
  `u.id`, `u.display_name`, `x.total_xp` from `user_xp x` joined on
  `x.user_id = u.id`, and
  `(select count(*) from attendances a where a.user_id = u.id)::bigint as
  meetings_attended`. Generate with the sqlc Docker command from `AGENTS.md`.
  Check the generated row: `TotalXp` and `MeetingsAttended` must be `int64`,
  not nullable or `interface{}`; if sqlc cannot type the view column, cast it
  in the query (`x.total_xp::bigint`).
  **Done when:** `sqlc generate` exits 0, `internal/profile/profiledb/` exists
  with `GetProfile`, no other generated file changed, and `go build ./...`
  passes.

- [x] 3. **Service, store, handler, wiring, and API reference.** Add
  `internal/profile/profile.go` (package doc, `Profile`, `ErrNotFound`,
  `Store` interface, `Service.Get`, which fills `Level` with `xp.Level`),
  `store.go` (`PgStore`, mapping no rows to `ErrNotFound`), and `handler.go`
  with `NewHandler(svc, logger, requireAuth)` and `Register` adding
  `GET /v1/users/{id}/profile` behind `requireAuth`, following
  `internal/book/handler.go`. Wire it in `main.go`. Add the path and a
  `Profile` schema to `openapi.yaml`, stating the level rule in the schema
  description. Add `profile_test.go` and `handler_test.go` with a fake store
  covering: the service derives the level from the stored total (0 XP is
  level 1; 30 XP is level 3); 200 with the exact JSON field set, for a
  non-admin caller viewing another member and viewing themselves; 404
  `member not found` for an unknown id and for malformed ids (`0`, `-1`,
  `abc`, an int64 overflow); 500 `internal` with no error detail; a missing
  identity gives 500 without calling the store; the route does not shadow or
  break `GET /v1/users` (register both handlers on one mux in a test only if
  that is cheap; otherwise rely on `go build` plus the pattern check below).
  Check that the pattern `GET /v1/users/{id}/profile` does not conflict with
  the account routes (`GET /v1/users`, `PUT/DELETE /v1/users/{id}/admin`,
  `DELETE /v1/users/{id}`); `ServeMux` panics at registration on a conflict,
  so starting the wiring in a test or `go vet` plus a run of the binary's
  route registration would show it.
  **Done when:** `gofmt -l .` prints nothing, `go vet ./...` is clean, and
  `go test ./...` passes.

## Files / areas

- `internal/xp/xp.go`, `internal/xp/xp_test.go`
- `internal/profile/queries.sql` (new)
- `internal/profile/profiledb/` (new, generated; never hand-edited)
- `internal/profile/profile.go`, `store.go`, `handler.go` (new)
- `internal/profile/profile_test.go`, `handler_test.go` (new)
- `sqlc.yaml` (new block)
- `main.go` (construct and register the handler)
- `openapi.yaml` (new path and schema)

Read for patterns, do not change: `internal/book/` (single-resource GET,
handler tests), `internal/library/` (read-only package with its own query).

## Data / contracts

No schema change. Sources:

- `users`: `id`, `display_name`, `deleted_at`.
- `user_xp` view: `total_xp` per active user, 0 when the member has no
  events. It sums awards and reversals.
- `attendances`: one row per confirmed attendance.

**Level rule (decided at spec review):** `level = 1 + total_xp / 15`, integer
division. Everyone starts at level 1; level 2 at 15 XP, level 3 at 30 XP.
There is no maximum level. This answers the "level formula" half of the
overview's open question "XP numbers".

**Request:** `GET /v1/users/{id}/profile`

**Authorization:** any signed-in member, through the existing `requireAuth`,
may view any active member's profile, including their own. No admin check.
The caller's identity is not used to choose the profile; only `{id}` is.

**Response 200:**

```json
{
  "user_id": "7",
  "display_name": "Ana",
  "meetings_attended": 3,
  "total_xp": 34,
  "level": 3
}
```

- `user_id` is a JSON string, like every id.
- `display_name` is member-entered plain text; the OpenAPI description says a
  UI must render it as text, never HTML.
- `meetings_attended`, `total_xp`, and `level` are JSON numbers.
  `meetings_attended` counts the member's confirmed attendances; an
  un-confirmed attendance no longer counts. `total_xp` is never negative
  because a reversal only cancels its own award.
- The email is never returned.

**Errors:**

- 401 (existing) without a valid session.
- 404 `not_found`, message `member not found`, when `{id}` is not a positive
  int64, names no user, or names a removed member (a removed member counts as
  missing, like the member routes).
- 500 `internal` with the generic message; the real error is logged with the
  request id.

**Consistency:** the profile is one SQL statement, so the three numbers come
from one snapshot.

## Testing

- Verify command (observed passing on `master` before this spec: `gofmt -l .`
  empty, `go vet ./...` clean, `go test ./...` all ok):
  `gofmt -l .`, `go vet ./...`, `go test ./...`.
- `xp.Level` is pure logic and gets a real unit test (step 1).
- Service and handler tests use a fake `Store` (step 3).
- The SQL (the join to `user_xp`, the attendance count, the removed-member
  filter) is checked only by sqlc compiling it; the repository has no
  database-backed tests. `/check` should try the endpoint against
  `docker compose up --build` for a member with no XP, and for a member after
  a proposal and a confirmed attendance, and report what was actually run.
- No browser tests: there is no UI.

## Notes for the AI

- Read the HTTP API, Database, Errors, and Testing sections of
  `blueprint/context/coding-standards.md` before writing code.
- `internal/profile` imports `internal/xp`, `internal/account`, and
  `internal/api` only.
- The level lives in `internal/xp` because it is an XP rule; the profile
  package only calls it.
- Do not add a write route, a list, pagination, caching, a migration, or
  extra profile fields.
- Do not reuse or export `account`'s user response; the profile must not
  carry the email.
- Update `openapi.yaml` in the same change as the handler.

## Open questions

Decided at spec review, recorded here so the reasoning is not lost:

1. **Level formula:** the owner chose 15 XP per level. The starting level of
   1 (rather than 0) is this spec's reading of that answer; say so if levels
   should start at 0.
2. **Who can view:** the owner chose any member's profile, not only the
   caller's own.

Still a default, change it at review if it is wrong:

3. **Duplicate meetings count twice.** If an admin created a meeting twice
   and confirmed a member on both copies (finding F-25), that member's
   `meetings_attended` and XP both count two. This feature does not change
   that.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":8805,"specSha256":"c56e52f78183691e2ffacb2cf45b5e7126c68a0f5cc219b3856e1db3d2b74cc6","branch":"refs/heads/feature/profile","head":"35fde1fd913af46d4f572032ca027db3fab94ada","baseRef":"refs/heads/master","baseCommit":"9e1ac83cb27dd6eda3744714b659a6e19d431dac","sourceTree":"2a2b3edc4239932f41c84fb68093b58322e68cf6","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 35fde1fd913af46d4f572032ca027db3fab94ada
**Base commit:** 9e1ac83cb27dd6eda3744714b659a6e19d431dac
**Base ref:** master
**Spec hash:** c56e52f78183691e2ffacb2cf45b5e7126c68a0f5cc219b3856e1db3d2b74cc6
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** runtime default (exact model not known until reviewer starts)
**Requested execution:** automatic
**Requested at:** 2026-11-27T15:26:49Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-27T15:28:41Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `9e1ac83cb27dd6eda3744714b659a6e19d431dac..35fde1fd913af46d4f572032ca027db3fab94ada` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`, `git merge-base master HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain=v1 --untracked-files=all`: pass (HEAD, merge base, and spec hash match the request; only `blueprint/context/findings.md` and `blueprint/context/review.md` differ)
- `git diff 9e1ac83..HEAD` (16 files, 2 commits): pass (whole delta read)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test ./...`: pass
- `go test -count=1 ./internal/profile/ ./internal/xp/`: pass (uncached)
- `go test -cover ./internal/profile/ ./internal/xp/`: pass (78.8% and 38.5%)
- `diff` of `internal/profile/profiledb/models.go` against `internal/library/librarydb/models.go`, package line aside: pass (identical)
- `docker compose ps`: pass (db healthy; the api container predates the target)
- `docker compose exec -T db psql` with `EXPLAIN` of the profile query and aggregate counts, inside `begin transaction read only`: pass
- `curl` to `http://127.0.0.1:8080/v1/users/1/profile` without credentials: unavailable as evidence (404 from the catch-all, so the running binary does not contain the route)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)
- `sqlc generate`: unavailable (not run; it writes files outside the reviewer's two permitted paths)

### Evidence

- Fields leaving the server: `profileResponse` in `internal/profile/handler.go` carries only `user_id`, `display_name`, `meetings_attended`, `total_xp`, `level`. The query selects only `u.id`, `u.display_name`, the XP total, and the attendance count; no email, admin flag, or password hash is read. `TestProfileRoute` compares the whole body, so an added field fails it.
- Who can call: the route is registered only through `requireAuth`, which is `accounts.RequireAuth` in `main.go`. `GetSessionIdentity` joins `users` with `deleted_at is null`, so a removed member's session is rejected. The path id, not the caller id, selects the profile; no write happens.
- Removed and unknown members: the query filters `u.deleted_at is null` and `user_xp` covers active users only; no row maps to `ErrNotFound`, and malformed, zero, negative, overflowing, unknown, and removed ids all return the same 404 body. Read-only run on the local database: 0 rows for the 4 removed users.
- Route patterns: all registered patterns were listed. `GET /v1/users/{id}/profile` shares a method and prefix only with `GET /v1/users` (different segment count); the other `/v1/users/{id}` patterns are `PUT` or `DELETE`. No conflict or shadowing.
- Query shape: one parameterized statement; `EXPLAIN` shows the id filter reaching the `user_xp` view and index scans on `users_pkey`, `xp_events_user_idx`, `attendances_user_id_idx`.
- Generated code: `queries.sql.go` carries the same SQL text as `queries.sql`; `models.go` matches the sibling generated package.
- `blueprint/future-ideas.md`: planning prose only; no secrets or credentials.
- No skipped, focused, or placeholder tests in `internal/profile` or `internal/xp`.

### Findings

- No new findings. No P0, P1, or P2 finding in the delta.
- F-30 [P3] open: re-examined, confirmed, unchanged.
- F-31 [P3] open: re-examined, confirmed, unchanged; reviewer evidence added.
- F-32 [P3] open: re-examined, confirmed, unchanged; reviewer evidence added.

### Remaining risk

- The route was not exercised over HTTP at the target commit: the local API container predates the feature and the reviewer did not rebuild or start a server. The Go store through pgx (`pgx.ErrNoRows` mapping, row scan) is therefore unobserved (F-31).
- `meetings_attended` above 0 was not observed: the local `attendances` table is empty.
- `go test -race ./...` unavailable on this machine (no cgo).
- `sqlc generate` not rerun; generated output was compared by reading only.
- The real combined route registration in `main.go` was not executed; the no-conflict conclusion rests on reading every pattern and on the package test's copied patterns (F-32).
- Any signed-in member can read every active member's display name and totals by walking ids. The spec records this as the owner's decision; the reviewer could not verify that decision from the repository beyond the spec.
- `openapi.yaml` states `total_xp` minimum 0. That holds for the current rules (positive awards, reversals cancel their own award); `xp.Award` itself accepts negative points, so a future negative rule would break the documented minimum.

## Try it now

Run or do:

Rebuild the stack so the API includes the new route (you run this): `docker compose up --build -d`. Then, in PowerShell, with a session token from `POST /v1/sessions`:

```powershell
curl.exe -s -H "Authorization: Bearer <token>" "http://localhost:8080/v1/users/2/profile"
```

Expected (user 2 is the local member "Ana", who had no XP and no attendances when this was written):

```json
{"user_id":"2","display_name":"Ana","meetings_attended":0,"total_xp":0,"level":1}
```

This proves:

Any signed-in member can read a member's profile, the email is not in the response, and a member with no XP is level 1.
