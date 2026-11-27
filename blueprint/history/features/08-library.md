# Feature: Library

**From build-plan:** feature 8
**Build attempt:** 1
**Branch:** feature/library
**Status:** verified

## Goal

Any signed-in member can list the club's books by status: proposed
(`reading_proposal`), currently reading (`currently_reading`), or already read
(`already_read`). One request returns everything a UI needs to draw one library
shelf: the book, its proposal (with vote count and the caller's vote), and its
reading when there is one.

## In scope

- One new read-only endpoint: `GET /v1/library?status=<status>&limit=&cursor=`.
- A new package `internal/library` (service, store, handler, sqlc queries),
  wired in `main.go`.
- `openapi.yaml` entry for the endpoint and its page schema.
- Unit tests for parameter validation, paging, and the HTTP contract.

## Out of scope

- Any write. Proposing, voting, picking, and finishing stay in their packages.
- Listing all statuses in one call, search, filters other than `status`, and
  sort options.
- Proposer or admin display names (no member-readable user endpoint exists
  yet; Profile is feature 11). Entries carry user ids only, like every other
  response today.
- Ratings, comments, files, and meetings on an entry (features 9, 12, 13, 14).
- A new migration or index. The club is one small group; the query filters
  `proposals` by `status` and orders by primary key.
- Changes to existing endpoints or their response shapes.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **Query and generated code.** Add `internal/library/queries.sql` with
  one `:many` query, `ListLibraryEntries`, and a matching `sqlc.yaml` block
  (package `librarydb`, out `internal/library/librarydb`, same options as the
  other blocks). The query selects from `proposals p` joined to `books b` and
  left-joined to `club_readings r on r.proposal_id = p.id`, where
  `p.status = sqlc.arg(status)::proposal_status` and
  `p.id < sqlc.arg(before_id)`, `order by p.id desc`,
  `limit sqlc.arg(row_limit)`. It returns the proposal columns, the book
  columns, the reading columns, `vote_count`, and `voted`, with the vote
  subqueries copied in meaning from `GetProposalWithVotes` in
  `internal/proposal/queries.sql` (removed members' votes do not count; `voted`
  is for `sqlc.arg(caller_id)`). Generate with the sqlc Docker command from
  `AGENTS.md`. Check the generated row type: the `club_readings` columns must
  be nullable types because of the left join; if sqlc does not infer that,
  fix the SQL (not the generated file).
  **Done when:** `sqlc generate` exits 0, `internal/library/librarydb/` exists
  with `ListLibraryEntries`, no other generated file changed, and
  `go build ./...` passes.

- [x] 2. **Service and store.** Add `internal/library/library.go` (package
  doc, `Entry` and `Page` types, `ValidationError`, `Store` interface,
  `Service.List`) and `internal/library/store.go` (`PgStore` over
  `librarydb`). `Service.List(ctx, callerID, statusParam, limitParam,
  cursorParam)` validates the three parameters as written under Data /
  contracts, asks the store for `limit+1` rows, and sets the next cursor the
  same way `account.Service.ListMembers` does. Add `library_test.go` with a
  fake store covering: each valid status is passed through; missing and
  unknown status; limit default, bounds, and non-numeric; cursor empty, valid,
  zero, negative, and non-numeric; exactly `limit` rows (no next cursor);
  `limit+1` rows (trimmed, next cursor is the last returned proposal id); a
  store error is wrapped, not turned into a validation error.
  **Done when:** `go test ./internal/library/` passes and `go vet ./...` is
  clean.

- [x] 3. **Handler, wiring, and API reference.** Add
  `internal/library/handler.go` with `NewHandler(svc, logger, requireAuth)` and
  `Register` adding `GET /v1/library` behind `requireAuth`, following
  `internal/book/handler.go` (identity check, `writeServiceError`,
  `internalError` with the request id). Wire it in `main.go` next to the other
  handlers. Add the path, the `status` / `limit` / `cursor` parameters, and
  `LibraryPage` / `LibraryEntry` schemas to `openapi.yaml`. Add
  `handler_test.go` covering: 200 with the exact JSON field set for an entry
  with a reading and one without (`"reading": null`); an empty result is
  `"entries": []`, never `null`; `next_cursor` is `null` on the last page and a
  string otherwise; 422 `validation_failed` for a bad `status`, `limit`, and
  `cursor`; 500 `internal` for a store error with no error detail in the body;
  the route is registered behind `requireAuth` (same approach the book handler
  tests use).
  **Done when:** `gofmt -l .` prints nothing, `go vet ./...` is clean, and
  `go test ./...` passes.

## Files / areas

- `internal/library/queries.sql` (new)
- `internal/library/librarydb/` (new, generated; never hand-edited)
- `internal/library/library.go`, `store.go`, `handler.go` (new)
- `internal/library/library_test.go`, `handler_test.go` (new)
- `sqlc.yaml` (new block)
- `main.go` (construct and register the handler)
- `openapi.yaml` (new path and schemas)

Read for patterns, do not change: `internal/account/members.go` (paging),
`internal/book/handler.go` and `internal/reading/handler.go` (handler shape,
date and timestamp formatting), `internal/proposal/queries.sql` (vote count).

## Data / contracts

No schema change. No stored data changes.

**Request:** `GET /v1/library`

| Query parameter | Rule |
|---|---|
| `status` | Required. Exactly one of `reading_proposal`, `currently_reading`, `already_read`. Missing, empty, or any other value: 422 `validation_failed`, message `status must be one of reading_proposal, currently_reading, already_read`. |
| `limit` | Optional, default 50. Integer 1 to 100, else 422 with `limit must be an integer from 1 to 100` (same as `GET /v1/users`). |
| `cursor` | Optional. Opaque to clients; it is the decimal proposal id of the last entry of the previous page. Must parse as a positive int64, else 422 with `cursor is not a value returned as next_cursor`. Empty means the first page. |

**Authorization:** any signed-in member, through the existing `requireAuth`.
No session: the existing 401. No admin check. The caller's id comes only from
the `account.Identity` in the request context and is used only to compute
`voted`.

**Response 200:**

```json
{
  "entries": [
    {
      "book": { "id": "12", "title": "Rayuela", "author": "Julio Cortázar", "created_by": "3", "created_at": "2026-11-26T18:00:00Z" },
      "proposal": { "id": "5", "book_id": "12", "proposed_by": "3", "status": "currently_reading", "pitch": null, "created_at": "2026-11-26T18:00:00Z", "vote_count": 4, "voted": true },
      "reading": { "id": "2", "proposal_id": "5", "book_id": "12", "status": "currently_reading", "starts_on": "2026-12-01", "ends_on": null, "created_by": "1", "created_at": "2026-11-27T18:00:00Z" }
    }
  ],
  "next_cursor": null
}
```

- `book`, `proposal`, and `reading` have exactly the fields, types, and
  formats of the existing `Book`, `Proposal`, and `Reading` schemas in
  `openapi.yaml` (ids as JSON strings, RFC 3339 UTC timestamps, `YYYY-MM-DD`
  dates, `vote_count` a JSON number). The OpenAPI entry uses `$ref` to them.
- `reading` is `null` when the proposal has no `club_readings` row, which is
  every `reading_proposal` entry. `reading.status` equals `proposal.status`.
- One entry per proposal. Order: proposal id descending (newest first).
- `entries` is always an array. `next_cursor` is a string when another page
  exists and `null` on the last page.
- `vote_count` follows the existing rule: removed members' votes do not
  count, for a proposal in any status.
- Title, author, and pitch are member-entered plain text; the OpenAPI
  descriptions already tell a UI to render them as text, and the `$ref` keeps
  that.

**Errors:** 401 (existing), 422 `validation_failed`, 500 `internal` with the
generic message; the real error is logged with the request id.

**Consistency:** the list is one SQL statement, so each page is a consistent
snapshot. A proposal that changes status between two page requests can be
missed or seen under its new status on a later call; that is accepted.

## Testing

- Verify command (observed passing on `master` before this spec: `gofmt -l .`
  empty, `go vet ./...` clean, `go test ./...` all ok):
  `gofmt -l .`, `go vet ./...`, `go test ./...`.
- New unit tests as listed in steps 2 and 3, using a fake `Store`.
- The SQL itself is checked only by sqlc compiling it; the repository has no
  database-backed tests. The joins, the vote count, and the ordering against a
  real Postgres are **not** covered by the automated tests. `/check` should
  try the endpoint against `docker compose up` (a proposed book, the current
  book, a finished book, and a member whose vote exists) and report what was
  actually run.
- No browser tests: there is no UI.

## Notes for the AI

- Read the HTTP API, Database, Errors, and Testing sections of
  `blueprint/context/coding-standards.md` before writing code.
- Keep `internal/library` read-only and independent: it must not import
  `internal/proposal`, `internal/book`, or `internal/reading`. It defines its
  own small response structs; the JSON must match the existing schemas, and
  the handler test pins the field names.
- Do not add an index, a migration, a view, caching, or a generic pagination
  helper. Copy the few lines of paging logic from `ListMembers`.
- Do not export or refactor the other packages' response types to share them.
- Validation lives in the service, like `ListMembers`; the handler only passes
  the raw query strings.
- Update `openapi.yaml` in the same change as the handler.

## Open questions

These have a default written into the spec above. Change them at review if the
default is wrong; neither blocks implementation.

1. **A book with several proposals appears once per proposal.** The overview
   lists this as an open edge case: an already-read book that is proposed
   again shows under `already_read` and under `reading_proposal`, and a book
   read twice shows twice under `already_read`. Default: keep one entry per
   proposal, because status lives on the proposal and each reading has its own
   dates. The alternative is one entry per book per status (latest proposal
   only).
2. **Order.** Default: newest proposal first for all three statuses. The
   proposed shelf is not sorted by votes on the server; a UI can sort the page
   it gets by `vote_count`. Sorting by votes on the server would need a
   different cursor.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":10770,"specSha256":"49a9b9896967257d4627b4805123a858b3916cec2c13c98c33a96ddd275228e5","branch":"refs/heads/feature/library","head":"88284c360aa72ddb643cae21d12e367ec670758b","baseRef":"refs/heads/master","baseCommit":"88284c360aa72ddb643cae21d12e367ec670758b","sourceTree":"43a05bd1d278949070c65bb9d029df519d1897d4","landing":"local-merge","absentOptional":[]} -->

## Try it now

Run or do:

Rebuild the stack so the API includes the new route (you run this): `docker compose up --build -d`. Then, in PowerShell, with a session token from `POST /v1/sessions`:

```powershell
curl.exe -s -H "Authorization: Bearer <token>" "http://localhost:8080/v1/library?status=already_read&limit=1"
```

Expected:

Status 200 and a body of this shape, holding the newest finished proposal in your local database:

```json
{"entries":[{"book":{"id":"…","title":"…","author":"…","created_by":"…","created_at":"…"},"proposal":{"id":"…","book_id":"…","proposed_by":"…","status":"already_read","pitch":null,"created_at":"…","vote_count":0,"voted":false},"reading":{"id":"…","proposal_id":"…","book_id":"…","status":"already_read","starts_on":"…","ends_on":"…","created_by":"…","created_at":"…"}}],"next_cursor":"…"}
```

`next_cursor` is a string when more finished proposals exist and `null` otherwise.

This proves:

The route is registered behind auth, filters by status, returns the nested book, proposal and reading for a finished book, and pages with a cursor.
