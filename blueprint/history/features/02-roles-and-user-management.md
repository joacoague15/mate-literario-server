# Feature: Roles and user management

**From build-plan:** feature 2
**Build attempt:** 1
**Branch:** feature/roles-and-user-management
**Status:** verified

## Goal

Admins manage the club's members. They list active members, grant or revoke
admin, and remove (soft-delete) members. The last active admin can never be
demoted or removed, even when two admins act at the same moment. The first
admin is created once, with a documented SQL command.

## In scope

- `GET /v1/users`: admin only. Lists active members, ordered by id, with
  `limit` + `cursor` pagination.
- `PUT /v1/users/{id}/admin`: admin only. Grants admin and returns `200` with
  the user. Granting to someone who is already an admin succeeds and changes
  nothing.
- `DELETE /v1/users/{id}/admin`: admin only. Revokes admin and returns `200`
  with the user. Revoking from a non-admin succeeds and changes nothing.
- `DELETE /v1/users/{id}`: admin only. Removes the member by setting
  `deleted_at`, and returns `204`. Their comments, votes, XP history and
  session rows stay. Their tokens stop working at once (the existing
  `GetSessionIdentity` join already filters `deleted_at`).
- Last-admin guard on revoke and remove, in one transaction that locks the
  active admin rows (`order by id for update`), as the overview's "Last admin"
  rule says.
- Admins may revoke their own admin or remove themselves, unless they are the
  last admin. A self-removed admin's token stops working immediately.
- `openapi.yaml`:
  - the four new operations
  - a shared `Internal` (`500`) response, referenced by every `/v1` operation,
    including the three existing account ones. This repairs finding F-05.
- `AGENTS.md`: the one-time first-admin SQL command, for local psql and for
  the production host's SQL console.

## Out of scope

- Members deleting their own account, editing a display name, and `GET` of a
  single user or of "me" (Profile is Feature 11).
- Restoring a removed member, or hard deletes.
- Deleting a removed member's session rows (they are already rejected at
  lookup).
- Any bootstrap code: no env var, seed, or CLI subcommand.
- Findings F-03, F-04, F-06 and F-07 (separate `/fix` work). New code in this
  feature follows the existing patterns and doesn't fix them in passing.
- Database integration tests (not opted in; see coding standards).
- CORS.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review.
`workflow.checkpointCommits` is `disabled`. `/complete` creates the single
feature commit on `feature/roles-and-user-management`. This feature changes
authorization and does destructive operations on shared user data, so the
configured `when-sensitive` independent review applies before `/complete`.

## Build steps

- [x] **1. Queries, store transaction, and the admin-change rule.**
  - Add these to `internal/account/queries.sql`, then regenerate with the
    sqlc Docker command from `AGENTS.md`:
    - `ListActiveUsers`: `id > $after` and `deleted_at is null`, ordered by
      `id`, with a `limit` parameter
    - `LockActiveAdmins`: `select id from users where is_admin and deleted_at
      is null order by id for update`
    - `GetActiveUserForUpdate`: by id, `deleted_at is null`, `for update`
    - `SetUserAdmin`: update `is_admin`, returning the user columns
    - `SoftDeleteUser`: `set deleted_at = now()` where `id = $1 and
      deleted_at is null`
  - Add `checkAdminChange(callerID int64, activeAdmins []int64, target User,
    op memberOp) error` in a new `internal/account/members.go`. It's a pure
    function:
    - returns `ErrForbidden` when the caller is not among `activeAdmins`
    - returns `ErrLastAdmin` when `op` is revoke or remove, the target is an
      admin, and `len(activeAdmins) == 1`
    - returns nil otherwise
  - Add `PgStore.ChangeMember(ctx, callerID, targetID, op)` in
    `internal/account/store.go`. In one transaction:
    1. lock the active admins
    2. lock and load the target (`ErrNotFound` if missing or removed)
    3. call `checkAdminChange`
    4. apply the change
    5. commit, and return the resulting user

    Add `PgStore.ListActiveUsers(ctx, afterID, limit)` in the same file.
    Extend the `Store` interface and the test `fakeStore`. The fake applies
    `checkAdminChange` to its in-memory admins.
  - Done when:
    - `go build ./...` passes
    - `sqlc diff` is clean
    - a table-driven `TestCheckAdminChange` passes under `go test ./...`. It
      covers: caller not an admin, grant, revoke another admin, revoke the
      last admin (self), remove the last admin (self), remove a non-admin
      while being the only admin, and revoke a non-admin.

- [x] **2. Service methods.**
  - In `members.go`:
    - `ListMembers(ctx, id Identity, limit, cursor string) (MemberPage,
      error)`
    - `GrantAdmin`, `RevokeAdmin`, and `RemoveMember(ctx, id Identity,
      targetID int64)`
  - Each one returns `ErrForbidden` right away when `!id.IsAdmin`. Change
    operations then call `store.ChangeMember`, which re-checks the caller
    under the lock.
  - `ListMembers` validates `limit` and `cursor` (see Data / contracts),
    fetches `limit+1` rows, and sets `NextCursor` only when more remain.
  - Add `ErrForbidden` and `ErrLastAdmin` next to the existing errors.
  - Done when `go test ./...` passes with service tests on the fake store:
    - a non-admin gets `ErrForbidden` for all four methods
    - limit and cursor validation boundaries: empty means default; `0`, `101`,
      `abc` and `-1` are rejected
    - pagination returns `NextCursor` only when there is another page
    - removed members are absent from the list
    - grant and revoke are idempotent
    - revoking or removing the last admin gives `ErrLastAdmin`
    - a removed member's token no longer authenticates

- [x] **3. Handlers and routes.**
  - In `handler.go`, register the four routes, each wrapped in `RequireAuth`.
  - Parse `{id}` with `r.PathValue("id")`. A value that isn't a positive
    decimal `int64` gives `404 not_found`.
  - Extend `writeServiceError` with:
    - `ErrForbidden` → `403 forbidden`
    - `ErrNotFound` → `404 not_found`
    - `ErrLastAdmin` → `409 last_admin`
  - Reuse the existing `userResponse` mapping.
  - Done when `go test ./...` passes a table-driven `httptest` test that runs
    `Handler.Register` on a mux with the fake store. It covers each route's
    success status and body shape, plus `401`, `403`, `404` (unknown id,
    removed id, `abc`), `409 last_admin` and `422` (bad limit).

- [x] **4. OpenAPI and docs.**
  - `openapi.yaml`:
    - add the four operations with every status listed below
    - add a `MemberPage` schema, and `Forbidden`, `NotFound` and `Internal`
      responses
    - reference `Internal` as `"500"` on all seven `/v1` operations, then mark
      F-05 `fixed` in `blueprint/context/findings.md`
  - `AGENTS.md` Commands gets a "First admin" note with the SQL from Data /
    contracts.
  - Done when `openapi.yaml` lists the routes `handler.go` registers, with
    matching statuses and codes, and `go build ./...` and `go test ./...`
    pass.

- [x] **5. Runtime check against the Compose database.**
  - Run the host binary against `docker compose up -d db` (port 8081 if the
    api container holds 8080), using curl and psql.
  - Done when each of these was observed:
    - sign up A and B, promote A with the documented SQL, and log A in again
      (or reuse the token, since `is_admin` is read on every request)
    - `GET /v1/users` as A gives `200` with both users; as B, `403`
    - A grants B, then B revokes A; A revoking itself while it is the last
      admin gives `409 last_admin`
    - concurrency: with A and B both admins, send "A revokes B" and "B
      revokes A" at the same time. Exactly one gets `200`, the other gets
      `403`, and psql shows one admin left.
    - remove B: `204`. B's token now gets `401`, B can't log in (`401`),
      signing up again with B's email gives `409`, and B is gone from the
      list.
    - an unknown id gives `404`, `/v1/users/abc/admin` gives `404`, and
      `?limit=0` gives `422`

## Files / areas

- `internal/account/queries.sql`, plus the regenerated
  `internal/account/accountdb/` (never hand-edited)
- `internal/account/members.go` (new): the `memberOp` type, `MemberPage`,
  `checkAdminChange`, and the service methods
- `internal/account/members_test.go` (new): rule, service and pagination
  tests
- `internal/account/store.go`: `ChangeMember`, `ListActiveUsers`
- `internal/account/service.go`: the `Store` interface, and `ErrForbidden`
  and `ErrLastAdmin`
- `internal/account/handler.go` and `handler_test.go`: routes, path and query
  parsing, error mapping, `httptest` coverage
- `internal/account/service_test.go`: `fakeStore` gains the new methods
- `openapi.yaml`, `AGENTS.md`, `blueprint/context/findings.md` (F-05 status
  only)
- No migration: the `users` columns already exist, and listing by id uses the
  primary key.

## Data / contracts

All four routes need `Authorization: Bearer <token>`. The caller's identity
comes only from the session; never from the path or body. Errors use the
existing `{"error":{"code","message"}}` shape.

**User object** (unchanged from 1b): `id` (string), `email`, `display_name`,
`is_admin`, `created_at` (RFC 3339 UTC).

**`GET /v1/users?limit=&cursor=`**

- `limit`: optional decimal integer from 1 to 100; the default is 50.
- `cursor`: optional and opaque to clients. It's the `next_cursor` value from
  the previous page; internally, the last id returned, as a decimal string.
  A cursor that isn't a non-negative decimal `int64` is invalid.
- Bad `limit` or `cursor` gives `422 validation_failed`, and the message names
  the parameter.
- `200`: `{"users": [User, ...], "next_cursor": "57"}`. `next_cursor` is
  `null` on the last page. Only active members are listed (`deleted_at is
  null`), ordered by id ascending.

**`PUT /v1/users/{id}/admin`** returns `200` User, with `is_admin: true`.
**`DELETE /v1/users/{id}/admin`** returns `200` User, with `is_admin: false`.
**`DELETE /v1/users/{id}`** returns `204` with no body.

**Error statuses** (all four routes unless noted):

| Status | code | When |
|---|---|---|
| 401 | `unauthenticated` | missing, unknown, or revoked token (existing `RequireAuth`) |
| 403 | `forbidden` | the caller is not an active admin; message "admin access required" |
| 404 | `not_found` | `{id}` not a positive integer, no such user, or the user is removed (change routes only) |
| 409 | `last_admin` | revoke or remove would leave no active admin; message "the last admin cannot be demoted or removed" |
| 422 | `validation_failed` | bad `limit` or `cursor` (list only) |
| 500 | `internal` | anything unexpected (logged with the request id) |

**Transaction for the three change routes** (`ChangeMember`). All of this runs
inside one transaction, and lock order is always admins first, then the target:

1. `begin`, then `defer tx.Rollback(ctx)`.
2. `LockActiveAdmins` gives `activeAdmins`.
3. `GetActiveUserForUpdate(targetID)`. No row gives `ErrNotFound`.
4. `checkAdminChange(callerID, activeAdmins, target, op)`.
5. Grant or revoke: `SetUserAdmin`, skipped when the value already matches.
   Remove: `SoftDeleteUser`.
6. `commit`.

Under READ COMMITTED, a transaction blocked on the admin lock re-reads the
locked rows after the other commits. A just-demoted caller therefore drops out
of `activeAdmins` and gets `403`. Two admins can't remove each other's admin
at the same moment.

Removal leaves `is_admin` unchanged on the removed row. Every admin check
filters `deleted_at is null`.

**First admin (`AGENTS.md`)**, run once after the owner signs up:

```sql
update users set is_admin = true
where lower(email) = lower('owner@example.com') and deleted_at is null;
```

Run it locally with `docker compose exec db psql -U mate -d mate_literario`,
and in production with the database host's SQL console.

## Testing

`go test ./...` is the gate. The tests are table-driven and use the
`fakeStore`:

- `checkAdminChange`: the full rule table in step 1.
- Service: forbidden for non-admins; limit and cursor validation; pagination
  and `NextCursor`; removed members hidden; idempotent grant and revoke;
  last-admin refusal; a removed member's token rejected.
- Handlers through `httptest`, on a mux built by `Handler.Register`: status,
  `code`, and body shape for every row of the error table, plus each success
  path.

The row locks, READ COMMITTED behavior, and real SQL have no automated
harness. Step 5 covers them manually against the Compose database, including
the concurrent mutual-revoke check.

## Notes for the AI

- Layers stay as in 1b. The handler parses and maps errors. The service
  authorizes, using `Identity.IsAdmin` for the fast check. The store owns the
  transaction and calls the pure `checkAdminChange` while holding the locks,
  so the rule is unit-tested while the locking stays in SQL.
- Never take a user id for the caller from the request. The target id is the
  only id that comes from the path.
- `fakeStore` is not concurrent. Don't claim it tests the race.
- Keep `ChangeMember` the single code path for grant, revoke and remove. No
  per-operation transactions.
- Don't log emails or tokens. Logging caller and target ids is fine.
- Regenerate sqlc with the Git Bash command in `AGENTS.md`
  (`MSYS_NO_PATHCONV=1 ...`). Its output is LF.
- The overview's open question "First-admin bootstrap" is resolved by the
  documented SQL. The plans are user-owned, so mention it at handoff rather
  than editing them.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":13586,"specSha256":"0a4eab53ebafa93ecc1e488dcb7a73a1c9d04e0d76775a8353ec7c93150dca4d","branch":"refs/heads/feature/roles-and-user-management","head":"8d5769e08085788a197b92c6d3976326890f9dbf","baseRef":"refs/heads/master","baseCommit":"5bb8207b45b0b29621adaf9bd9e8302db4d25711","sourceTree":"abc33e08d896e9236878e25869386a291930a361","landing":"local-merge","absentOptional":[]} -->

## Findings

### 2/F-01 [P3] closed - Compose publishes Postgres on all host interfaces with example credentials

**File:** docker-compose.yml:9
**Found:** 2026-11-25 by /audit independent (scope: current; lens: security)
**Why it matters:** `"5432:5432"` binds the dev database to every host
interface (Docker also bypasses host firewalls such as ufw on Linux). With the
`.env.example` credentials copied as-is, anyone on the same network can log in
to the local database. Low impact because it is local dev data only.
**Suggested fix:** Bind to loopback: `"127.0.0.1:5432:5432"` (optionally the
same for `"127.0.0.1:8080:8080"`). Host `go run .`, `psql` via `docker compose
exec`, and the `api` service (which uses the compose network) all keep working.
Current requirement lost: None (LAN access to the dev database is not a
requirement).
**Resolution:** Fixed in `a205a45` (fix: line endings and local-only compose
ports). Closed 2026-11-26 by /audit (scope: full): docker-compose.yml:9 now
publishes `"127.0.0.1:5432:5432"` and :24 `"127.0.0.1:8080:8080"`. The api
service still reaches the database over the compose network (`@db:5432`), so
nothing else changed.

### 2/F-02 [P2] closed - No .gitattributes: Windows checkouts turn sources to CRLF and fail gofmt

**File:** .gitattributes (missing)
**Found:** 2026-11-25 by /audit (scope: full; lens: quality)
**Why it matters:** The machine's system git config sets `core.autocrlf=true`
and the repo declares no line-ending policy. Committed blobs are LF
(`git ls-files --eol` shows `i/lf`), but every checkout rewrites the working
tree as CRLF (`w/crlf`). On a clean `master`, the documented format check
`gofmt -l .` lists all 6 Go files, and `go mod tidy -diff` reports a full diff
of `go.sum`. Every later `/implement` and `/complete` gate that runs gofmt
will fail spuriously, or tempt a "reformat everything" change. Blueprint's
overview fingerprint also hashes working-tree bytes, so the CRLF plans will
look like drift.
**Suggested fix:** Add a one-line `.gitattributes` with `* text=auto eol=lf`.
Commit it, then refresh the working copy from a clean tree (for example
`git rm -r --cached -q . && git reset --hard`, run only with no uncommitted
work) so the files come back as LF. Committed history is unaffected because
the index is already LF. Current requirement lost: None.
**Resolution:** Fixed in `a205a45`. Closed 2026-11-26 by /audit (scope: full):
`.gitattributes` holds `* text=auto eol=lf`; `git ls-files --eol` shows no
`w/crlf` file and no non-LF text blob; `gofmt -l .` is empty and
`go mod tidy -diff` is clean on `master` (5bb8207).

### 2/F-05 [P3] closed - openapi.yaml omits the 500 internal response

**File:** openapi.yaml:54
**Found:** 2026-11-25 by /audit independent (scope: current; lens: quality)
**Why it matters:** The spec's Data / contracts section says unexpected errors
return `500 internal`, and step 5 asks for every listed status. All three
account endpoints can return it (`writeServiceError` default branch,
`RequireAuth` lookup failure, logout delete failure in
internal/account/handler.go:46 and :116), but no operation documents a `500`
response, so the future UI's reference is incomplete.
**Suggested fix:** Add one shared `components/responses/Internal` (Error
schema, code `internal`) and reference it as `"500"` on the three `/v1`
operations. Current requirement lost: None.
**Resolution:** Repaired 2026-11-26 in Feature 2 (feature/roles-and-user-management)
step 4: a shared `components/responses/Internal` (code `internal`) is
referenced as `"500"` on all seven `/v1` operations, including sign-up, log
in, and log out. Awaiting /audit re-review.
Closed 2026-11-26 by /audit independent (scope: current; base 5bb8207, target
8d5769e): openapi.yaml:67, :95, :115, :134, :154, :180 and :192 reference
`components/responses/Internal` (Error schema, code `internal`), covering every
`/v1` operation `handler.go` registers. Each matches a real 500 path
(`internalError` via `RequireAuth`, `identity`, and the `writeServiceError`
default). No new defect introduced.

## Independent review

**Status:** passed
**Target commit:** 8d5769e08085788a197b92c6d3976326890f9dbf
**Base commit:** 5bb8207b45b0b29621adaf9bd9e8302db4d25711
**Base ref:** master
**Spec hash:** 0a4eab53ebafa93ecc1e488dcb7a73a1c9d04e0d76775a8353ec7c93150dca4d
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-26T14:58:29Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-26T15:01:11Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`, `git merge-base master HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain --untracked-files=all`: pass (HEAD, merge base, and spec hash match the request; only review.md and findings.md differ from the target)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test -count=1 ./...`: pass (account, api, config)
- `gofmt -l .`: pass (no files listed)
- `docker run --rm --pull=never ... sqlc/sqlc:1.29.0 diff` (read-only mount): pass (generated code matches queries and migrations)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)

### Evidence

- Reviewed all 12 changed files in the delta: internal/account/{queries.sql, accountdb/queries.sql.go, store.go, service.go, members.go, handler.go, members_test.go, handler_test.go, service_test.go}, openapi.yaml, AGENTS.md, and the spec. Also read the users schema (00001_initial_schema.sql) and the existing session and login queries for context.
- Security: the caller id comes only from the session (`RequireAuth`, then `IdentityFrom`). The path supplies only the target id. All four routes are wrapped in `RequireAuth`. The service refuses non-admins before any store call, and `ChangeMember` re-checks the caller against the locked active-admin set. `GetSessionIdentity` and `GetActiveUserByEmail` filter `deleted_at`, so a removed member's tokens and logins stop working. `users_email_key` keeps a removed member's email taken. No emails or tokens are logged; 500 bodies are generic.
- Concurrency (by reasoning, not executed): `LockActiveAdmins` locks admin rows in id order before the target. Under READ COMMITTED, a waiter re-evaluates `is_admin and deleted_at is null` on rows changed by the committed transaction, so a just-demoted or just-removed caller drops out (403), and the count can only be too low, which gives a conservative 409, never too high. Every demotion of an admin locks that admin's row, so the last-admin guard holds.
- Contract: routes, statuses, and codes in handler.go match openapi.yaml and the spec's error table. `next_cursor` is null on the last page, `users` is never null, and fetching limit+1 rows decides the cursor. Limit is 1-100 with default 50, and the cursor must be a non-negative int64.
- Tests: `TestCheckAdminChange` covers the full rule table from step 1. The service tests cover forbidden, validation boundaries, pagination, removed members hidden, idempotent grant and revoke, the last admin, and a removed member's token. `TestMemberRoutes` covers each success path plus 401, 403, 404 (unknown, removed, `abc`), 409, and 422. It has no 500 case (F-08).
- Ledger: F-05 was re-examined against openapi.yaml (all seven `/v1` operations reference `Internal`) and is now closed.

### Findings

- F-08 [P3] open: the member routes' 500 internal row has no handler test (internal/account/handler_test.go:77)
- F-05 [P3] moved from fixed to closed after re-review

### Remaining risk

- `go test -race ./...` is unavailable locally (CGO_ENABLED=0, no C compiler). `fakeStore` is not concurrent and no test exercises concurrency.
- Row locking, READ COMMITTED re-evaluation, and the real SQL have no automated harness (DB integration tests not opted in). This review checked them by reasoning only. It relies on the spec's manual step 5 runtime check, which the reviewer did not re-run (servers and database were out of bounds).
- Rare deadlock edge case (unverified): a transaction whose `LockActiveAdmins` snapshot predates a concurrent grant, targeting that newly granted admin, can deadlock with a later transaction that locks the new admin first. Postgres aborts one side (`40P01`), which surfaces as `500 internal`. Data integrity and the last-admin guard are unaffected. At club scale, the likelihood is negligible.
- New store calls run without a deadline (existing F-04, out of scope for this feature by the spec).

## Try it now

Run or do (PowerShell; first `docker compose up -d --build` so the container has this code):

```powershell
$r = Invoke-RestMethod -Method Post -Uri http://localhost:8080/v1/users -ContentType "application/json" -Body (@{email="owner.try@example.com"; password="123"; display_name="Owner"} | ConvertTo-Json)
docker compose exec db psql -U mate -d mate_literario -c "update users set is_admin = true where lower(email) = lower('owner.try@example.com') and deleted_at is null;"
Invoke-RestMethod -Uri http://localhost:8080/v1/users -Headers @{Authorization = "Bearer $($r.token)"}
```

Expected:

psql prints `UPDATE 1`; the last call returns `users`, a list of active members that includes `owner.try@example.com` with `is_admin` = `True`, and `next_cursor` is empty (the local database has fewer than 50 members).

This proves:

The documented first-admin SQL makes an admin, and that admin can list members through `GET /v1/users`.
