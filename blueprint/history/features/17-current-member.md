# Feature: Current member

**From build-plan:** feature 17
**Build attempt:** 1
**Branch:** feature/current-member
**Status:** verified

## Goal

A signed-in client can ask the API who it is. `GET /v1/users/me` returns the
caller's own account (id, email, display name, admin flag, sign-up date), so
a UI that holds only a stored token can restore its session after a page
reload and decide whether to show the admin screens.

## In scope

- One new endpoint, `GET /v1/users/me`, for any signed-in member.
- One new read-only query that loads an active user by id.
- `openapi.yaml`: the new operation (`getCurrentMember`, tag Accounts).
- Tests for the service method and the route.

## Out of scope

- Changing one's own account (display name, email, password) and deleting
  one's own account. No such endpoint exists and none is planned here.
- XP, level, and meetings attended. Those stay on
  `GET /v1/users/{id}/profile`; the client calls it with the `id` this
  endpoint returns.
- `me` as an alias for an id on any other path. `GET /v1/users/me/profile`
  keeps answering `404`, like any other malformed id.
- Information about the session itself (when it was created, other sessions).
- Features 18 and 19.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] **1. Query and store.** Add `GetActiveUser :one` to
  `internal/account/queries.sql`: the same columns and `where` as
  `GetActiveUserForUpdate`, without `for update`. Regenerate with sqlc
  (`MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src" -w /src
  sqlc/sqlc:1.29.0 generate`); never hand-edit generated code. Add
  `GetActiveUser(ctx, id int64) (User, error)` to the `Store` interface and
  to `PgStore`, returning `ErrNotFound` when no active user has that id, and
  to the test `fakeStore`.
  **Done when:** `go build ./...` and `go vet ./...` pass, and the generated
  diff under `internal/account/accountdb/` contains only the new query.

- [x] **2. Service.** Add `Service.CurrentMember(ctx, id Identity) (User,
  error)`: load the user `id.UserID` through the store. A missing or removed
  user becomes `ErrUnauthenticated`; any other store error is wrapped and
  returned. Add tests in `internal/account/service_test.go`.
  **Done when:** `go test ./internal/account/` passes with cases for: a
  member gets their own account; an admin gets `IsAdmin` true; a user removed
  after authenticating gets `ErrUnauthenticated`; a store failure is returned
  as an unexpected error, not as `ErrUnauthenticated`.

- [x] **3. Route.** Register `GET /v1/users/me` behind `RequireAuth` in
  `Handler.Register` and add the handler. It answers `200` with the existing
  `userResponse`. `ErrUnauthenticated` from the service is answered with the
  existing `writeUnauthenticated`; add that case to `writeServiceError` only
  if no existing route can be affected by it, otherwise handle it in the new
  handler. Add route tests in `internal/account/handler_test.go`.
  **Done when:** `go test ./internal/account/` passes with cases for: a valid
  token gets `200` and the five fields of the caller, not of another member;
  no token and an unknown token get `401` `unauthenticated` with
  `WWW-Authenticate: Bearer`; a logged-out token gets `401`; a member removed
  between the token check and the lookup gets `401`; `POST /v1/users/me`
  stays `404`; `GET /v1/users/me/profile` is not routed to the new handler.

- [x] **4. API reference.** Add `/v1/users/me` to `openapi.yaml` after
  `/v1/sessions/current`: `get`, tag `Accounts`, `operationId:
  getCurrentMember`, summary `View the signed-in member`, a description that
  starts with `Any member.` and states the contract below, `security:
  bearerAuth`, responses `200` (schema `User`), `401`
  (`#/components/responses/Unauthenticated`), `500`
  (`#/components/responses/Internal`). Mention in the `logIn` and `signUp`
  descriptions, in one sentence each, that the same `user` object can be
  fetched again from `getCurrentMember`.
  **Done when:** `docker run --rm -v "${PWD}:/spec" redocly/cli lint
  /spec/openapi.yaml` reports the file valid with the same 4 warnings, and
  the reference has 37 operations, each with a unique `operationId`.

- [x] **5. Final gate.** Run `gofmt -l .` (no output), `go vet ./...`,
  `go build ./...`, and `go test ./...`.
  **Done when:** all four pass.

## Files / areas

- `internal/account/queries.sql`, `internal/account/accountdb/` (generated)
- `internal/account/store.go`, `internal/account/service.go`,
  `internal/account/handler.go`
- `internal/account/service_test.go`, `internal/account/handler_test.go`
- `openapi.yaml`

No migration, no new package, no new dependency, no new setting.

## Data / contracts

### `GET /v1/users/me`

- **Who:** any signed-in member. The caller is taken only from the session
  token (`account.Identity` set by `RequireAuth`); the request has no id, no
  query parameter, and no body, and none is read.
- **`200`:** the existing `User` object, the same shape sign up and log in
  return under `user`:

  ```json
  {
    "id": "7",
    "email": "ana@example.com",
    "display_name": "Ana",
    "is_admin": false,
    "created_at": "2026-11-25T20:00:00Z"
  }
  ```

  `id` is a string; `created_at` is RFC 3339 in UTC. The values are read from
  the database on each call, so a change to `is_admin` made by another admin
  shows on the next call.
- **`401` `unauthenticated`**, message `missing or invalid token`, with
  `WWW-Authenticate: Bearer`: no token, a malformed `Authorization` header,
  an unknown or logged-out token, or a token whose member has been removed.
  This includes the rare case of a member removed between the token check
  and the lookup.
- **`500` `internal`**, message `internal server error`: a database failure.
  The error is logged with the request id; nothing about it is returned.
- No `403`, no `404`, no `422`: every signed-in member may call it and there
  is no input.
- The email is returned only to its owner. This endpoint never returns
  another member's account.

### Routing

- `GET /v1/users/me` is a fixed path. It does not conflict with
  `GET /v1/users` or `GET /v1/users/{id}/profile` (different number of
  segments), and no existing route is `GET /v1/users/{id}`.
- Other methods on `/v1/users/me` are unchanged: `DELETE /v1/users/me` still
  reaches `removeMember`, where `me` is a malformed id and answers `404`
  `user not found` after the token check; `POST` and `PUT` answer `404`.

### Query

```sql
-- name: GetActiveUser :one
select id, email, display_name, is_admin, created_at
from users
where id = $1
  and deleted_at is null;
```

No lock: the endpoint only reads.

## Testing

- `internal/account/service_test.go`: the cases in step 2, against the
  existing `fakeStore`.
- `internal/account/handler_test.go`: the cases in step 3, through
  `Handler.Register` on a `ServeMux`, following `TestRequireAuth` and
  `TestMemberRoutes`.
- The new SQL is not run by any automated test (the account tests use a fake
  store, as for every other query in this package). `/implement` either runs
  the endpoint once against the local database if it is up, or states plainly
  that the SQL was verified by reading only.
- Final gate: `gofmt -l .`, `go vet ./...`, `go build ./...`,
  `go test ./...`. Observed before this spec: build and tests pass on `main`
  at `5eef849`.

## Notes for the AI

- Reuse `userResponse` and `toUserResponse`; do not add a second user shape.
- Do not put the email or display name into `Identity`, and do not change
  `GetSessionIdentity`. Other packages depend on `Identity` as it is.
- Do not change the status or body of any existing route.
- Register the route with the others in `Handler.Register`; no change to
  `main.go` is needed.
- Follow the reference's order of checks: the token is the only check here.
- Update `openapi.yaml` in the same change, as `AGENTS.md` requires.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":8123,"specSha256":"c7d8fac29459bd32fa7d27ba4435f2b95b493c9ed08dbe2313998232e348333a","branch":"refs/heads/feature/current-member","head":"049f94a7085b6ce9ba9c22d36743dc8df62b3795","baseRef":"refs/heads/main","baseCommit":"5eef8492dcfa9d6e42acfde9f324d5c09cc00ab1","sourceTree":"a66f2fb4fb08de5f81decfc522bade6f61493492","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 049f94a7085b6ce9ba9c22d36743dc8df62b3795
**Base commit:** 5eef8492dcfa9d6e42acfde9f324d5c09cc00ab1
**Base ref:** main
**Spec hash:** c7d8fac29459bd32fa7d27ba4435f2b95b493c9ed08dbe2313998232e348333a
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-12-01T14:37:51Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-01T14:39:36Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `5eef8492dcfa9d6e42acfde9f324d5c09cc00ab1..049f94a7085b6ce9ba9c22d36743dc8df62b3795` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`, `git merge-base main HEAD`, `git status --porcelain --untracked-files=all`, `sha256sum blueprint/context/current-feature.md`: pass (HEAD equals the target, the merge base with `main` equals the base, the spec hash matches, and only `blueprint/context/review.md` and `blueprint/context/findings.md` differ from the target)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test ./...`: pass (all 16 packages with tests; results other than `internal/account` came from Go's test cache)
- `go test ./internal/account/ -run TestCurrentMember -v`: pass (5 service cases, 11 route cases)
- `go test -cover ./internal/account/`: pass (60.8% of statements)
- `docker run --rm -v <repo>:/spec redocly/cli lint /spec/openapi.yaml`: pass (valid, the same 4 warnings; none in the new operation)
- `go test -race ./...`: unavailable (needs cgo, which this machine lacks)
- sqlc regeneration to confirm the generated code is reproducible: unavailable (not in the reviewer's permitted commands; compared by reading)
- Live HTTP run of `GET /v1/users/me` against a database: unavailable (the reviewer was not allowed to start the server or query the database)
- Blueprint run-state helper (`run-state.mjs`): unavailable (it writes `blueprint/.state/run.json`, outside the reviewer's permitted write set; the Audit skill treats this as a warning)

### Evidence

- Reviewed the complete base..target delta: `internal/account/queries.sql`, `accountdb/queries.sql.go` (generated), `store.go`, `service.go`, `handler.go`, `service_test.go`, `handler_test.go`, `openapi.yaml`, and the spec. No file outside the spec's Files / areas changed.
- Security: the handler takes the caller only from `Identity` set by `RequireAuth` (handler.go:135-139); it reads no path value, query parameter, or body, so a client cannot name another member. The query is parameterized, keyed by primary key, and filters `deleted_at is null`. The response is the existing `userResponse`, with no password hash or token; the route test asserts the body holds no other member's email. A removed member maps to `401` with `WWW-Authenticate: Bearer`; a store failure maps to `500 internal` with the error text logged, not returned (asserted by the "store failure" case). Nothing logs the email.
- Quality: `ErrUnauthenticated` is handled in the new handler, so `writeServiceError` and every existing route's status mapping are unchanged. `userResponse` and `toUserResponse` are reused, `Identity` and `GetSessionIdentity` are untouched, and the generated diff contains only the new query, whose SQL matches `queries.sql` and the spec.
- Routing: all 37 `mux.Handle` patterns were listed and read. `GET /v1/users/me` conflicts with none; the tests confirm `POST /v1/users/me` and `GET /v1/users/me/profile` are not routed to it and `DELETE /v1/users/me` still answers `404 not_found` from `removeMember`.
- Performance: two single-row primary-key or unique-index reads per request, no lock, no transaction, no loop. The missing deadline is the existing F-04.
- Tests: every case in the spec's steps 2 and 3 is present and passes, plus a fresh-admin-flag case and a store-failure route case. No skipped, focused, or placeholder tests in the delta. The `200` cases assert the caller's email, display name, and admin flag by value, and `id` and `created_at` only by presence.
- `openapi.yaml`: 37 operations, no duplicate `operationId`; `/v1/users/me` follows `/v1/sessions/current` with the tag, id, summary, security, and `200`/`401`/`500` responses the spec requires, and `signUp` and `logIn` each mention `getCurrentMember`.
- The ledger held no `fixed` entry, so nothing was closed.

### Findings

- Added: F-46 [P3] open - the current-member query and its store mapping have no automated or recorded run
- Updated, still open: F-04 [P3] (the new store call also runs without a deadline), F-08 [P3] (the new `500` test covers only the new route), F-32 [P3] (the profile package's copied pattern list now omits `GET /v1/users/me`)
- No P0, P1, or P2 finding was added. No P0 or P1 finding is `open` or `fixed` in the ledger.

### Remaining risk

- The new SQL and `PgStore.GetActiveUser` were verified by reading only; no one has a recorded run of `GET /v1/users/me` against a real database for this commit (F-46).
- The combined route registration in `main.go` was not executed; the absence of a `ServeMux` conflict was checked by reading all 37 patterns (F-32).
- `go test -race ./...` is unavailable on this machine (no cgo). The delta adds no goroutine or shared state.
- sqlc was not re-run by the reviewer; the generated file was compared with `queries.sql` by reading.
- The Blueprint run-state helper was not run, so the dashboard shows no activity for this review.
- Adapter, model, and fresh-context fields are declared metadata, not proof.

## Try it now

Run or do:

Rebuild the local stack, log in with an account that exists in your local database, and ask who you are (PowerShell, Docker Desktop running; put your own email and password in the second line):

```powershell
docker compose up --build -d
$s = Invoke-RestMethod -Method Post http://localhost:8080/v1/sessions -ContentType application/json -Body '{"email":"<your email>","password":"<your password>"}'
Invoke-RestMethod http://localhost:8080/v1/users/me -Headers @{ Authorization = "Bearer $($s.token)" }
```

Expected:

Your own account, with these five fields and no others:

```text
id           : <your id>
email        : <your email>
display_name : <your display name>
is_admin     : <True or False>
created_at   : <when you signed up, UTC>
```

Running the third line without the `-Headers` part fails with `401` and the code `unauthenticated`.

This proves:

The running server returns the signed-in member's own account from the token alone, and refuses a request with no token.
