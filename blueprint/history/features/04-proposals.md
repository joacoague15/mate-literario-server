# Feature: Proposals

**From build-plan:** feature 4
**Build attempt:** 1
**Branch:** feature/proposals
**Status:** verified

## Goal

Members recommend books for the club to read. Any logged-in member can propose
a book from the catalog with an optional pitch. Anyone logged in can view a
proposal. A book has at most one open proposal (`reading_proposal`) at a time.
Proposing a book that already has one returns the existing proposal, so a
retried or racing request never creates a second one.

Decisions taken during `/feature` (user-confirmed 2026-11-26):

- **Duplicate proposal:** return `200` with the existing open proposal, write
  nothing, and drop the second pitch. Feature 6 (Voting) will add the caller's
  vote as a side effect of this same response, as the overview's "Duplicate
  proposal" rule describes. That resolves the overview's open question
  "Duplicate proposal -> vote (Feature 4)". The response shape does not change
  when Feature 6 lands.
- **Pitch:** optional, trimmed, at most 1,000 characters (runes). A missing,
  empty, or whitespace-only pitch is stored as SQL `NULL` and returned as
  `null`.

## In scope

- `POST /v1/books/{id}/proposals`: any authenticated member. Body
  `{"pitch": "..."}`, where `pitch` is optional. `{}` is a valid body.
  - `{id}` must be a positive int64. Anything else gives `404` `book not
    found`, checked before the body is read. An id with no book also gives
    `404` `book not found`.
  - A new proposal is stored with `status = reading_proposal`, the trimmed
    pitch (or `NULL`), and `proposed_by` = the caller from the session.
    Returns `201` with the proposal.
  - If the book already has a `reading_proposal`, nothing is written. Returns
    `200` with the existing proposal as stored, keeping its original
    `proposed_by` and pitch. The new pitch is still validated first, so an
    invalid pitch gives `422` even for a duplicate.
- `GET /v1/proposals/{id}`: any authenticated member. Returns `200` with the
  proposal in any status. A missing id, or anything other than a positive
  integer, gives `404` `proposal not found`.
- `openapi.yaml`: both operations, a `ProposalID` parameter, a
  `ProposalNotFound` response, and `CreateProposalRequest` and `Proposal`
  schemas.
- `main.go`: register the proposal routes next to the account and book
  routes.

## Out of scope

- XP for proposing (Feature 5). Proposals created before Feature 5 get no XP
  unless Feature 5 chooses to backfill them; that is Feature 5's decision.
- Votes, vote counts, and turning a duplicate into a vote (Feature 6).
- Picking a proposal to read, finishing it, or adding a book directly
  (Feature 7). Nothing moves a proposal out of `reading_proposal` yet.
- Listing proposals or books by status (Feature 8, Library).
- Editing, withdrawing, or deleting a proposal. The overview says proposals are
  never deleted or withdrawn.
- Proposing by title and author in one call. Clients first call
  `POST /v1/books` (find-or-create) and then propose the returned id.
- Refusing to propose a book that is `currently_reading`. The schema's
  live-proposal index covers only `reading_proposal`, and no proposal can be
  `currently_reading` until Feature 7, so Feature 4 adds no rule for it.
- Embedding the book's title or author, or the proposer's display name, in the
  response. Adding fields later does not break clients.
- A new migration. The F-12 `proposals (book_id)` index is not needed here:
  the only book-keyed query in this feature reads the open proposal, which the
  partial unique index `proposals_one_open_per_book` already serves. F-12 stays
  open for Feature 8.
- Open findings F-03, F-04, F-06 to F-12 belong to separate `/fix` work.
- Database integration tests (not opted in) and CORS.

## Build loop

`workflow.stepReview` is `feature`: build all steps, then stop once for review.
`workflow.checkpointCommits` is `disabled`. `/complete` creates the single
feature commit on `feature/proposals`. Member-supplied text is written to a
shared persisted table, so the configured `when-sensitive` independent review
applies before `/complete`.

## Build steps

- [x] **1. Queries and store.**
  - Add `internal/proposal/queries.sql`. Every query returns the explicit
    column list `id, book_id, proposed_by, status, pitch, created_at`:
    - `CreateProposalIfAbsent :one`: `insert into proposals (book_id,
      proposed_by, pitch) values (...) on conflict (book_id) where status =
      'reading_proposal' do nothing returning ...`. Check that sqlc 1.29
      accepts this partial-index conflict target. If it does not, use a bare
      `on conflict do nothing` with a comment explaining why it is
      equivalent: the other unique constraints are the identity PK and
      `unique (id, book_id)`, which a new row cannot violate, and
      `proposals_one_currently_reading`, which a `reading_proposal` row
      cannot violate. `pitch` is a nullable parameter (`sqlc.narg`).
    - `GetOpenProposalForBook :one`: `where book_id = $1 and status =
      'reading_proposal'`.
    - `GetProposal :one`: by `id`.
  - Add a third `sql` entry to `sqlc.yaml`: queries
    `internal/proposal/queries.sql`, package `proposaldb`, out
    `internal/proposal/proposaldb`, `pgx/v5`, with the same `timestamptz` ->
    `time.Time` override. Regenerate with the sqlc Docker command from
    `AGENTS.md`. Never hand-edit the output.
  - `internal/proposal/store.go`, a `PgStore` with:
    - `FindOrCreate(ctx, bookID, proposedBy int64, pitch *string) (Proposal,
      bool, error)`. It runs `CreateProposalIfAbsent`.
      - A foreign-key violation (`23503`) on the `book_id` constraint maps to
        `ErrBookNotFound`. Match on `pgconn.PgError` code and constraint
        name, like `account`'s unique-violation mapping. Confirm the
        constraint name (Postgres default `proposals_book_id_fkey`) from the
        migration's inline `references`. `ON CONFLICT DO NOTHING` does not
        suppress foreign-key errors.
      - On `pgx.ErrNoRows` (a conflict), it runs `GetOpenProposalForBook`
        and returns `created=false`. Under READ COMMITTED the second
        statement sees the row that caused the conflict, so this needs no
        transaction. If the lookup finds no row, the open proposal changed
        status in between, which cannot happen before Feature 7. Return a
        wrapped error (500) with a comment naming Feature 7.
    - `Get(ctx, id int64) (Proposal, error)`, which maps no rows to
      `ErrNotFound`.
  - **Done when:** `go build ./...` and `go vet ./...` pass, and the generated
    `internal/proposal/proposaldb` exists and builds.

- [x] **2. Service and validation.**
  - `internal/proposal/proposal.go` (package comment here):
    - the `Proposal` type: `ID`, `BookID`, `ProposedBy int64`, `Status
      string`, `Pitch *string` (nil when none), `CreatedAt time.Time`.
      `Status` holds the database enum value as a string.
    - `ErrNotFound` (`proposal not found`), `ErrBookNotFound` (`book not
      found`), and a `ValidationError{Field, Message}` that mirrors `book`'s
    - a consumer-owned `Store` interface (`FindOrCreate`, `Get`)
    - `Service` with `Create(ctx, callerID, bookID int64, pitch string)
      (Proposal, bool, error)` and `Get(ctx, id int64) (Proposal, error)`
  - Pitch validation: trim with `strings.TrimSpace`. An empty result gives a
    nil pitch. Otherwise count runes with `utf8.RuneCountInString`; over
    1,000 gives `pitch must be at most 1000 characters`, and a NUL rune gives
    `pitch must not contain NUL characters` (Postgres `text` cannot store
    0x00). Check length first, like `book`.
  - **Done when:** service tests pass with a hand-written fake store. They
    cover:
    - an empty string and whitespace-only pitch reaching the store as nil
    - a trimmed pitch reaching the store
    - 1,000 runes, including multibyte, accepted; 1,001 runes rejected
    - NUL rejected
    - the `created` flag passing through, and a duplicate keeping the
      original pitch and proposer
    - `ErrBookNotFound` and `ErrNotFound` passing through
    - the store not being called when validation fails

- [x] **3. HTTP handler and routing.**
  - `internal/proposal/handler.go`, following `internal/book/handler.go`:
    - `NewHandler(svc *Service, logger *slog.Logger, requireAuth
      func(http.Handler) http.Handler)`
    - `Register(mux)` adds `POST /v1/books/{id}/proposals` and
      `GET /v1/proposals/{id}`, both wrapped in `requireAuth`
    - the caller comes from `account.IdentityFrom(r.Context())` (identity
      missing gives a logged 500)
    - create order: identity, then the path id (404 `book not found`), then
      `api.DecodeJSON` into `{pitch string}` (`api.WriteInvalidJSON` on
      failure), then the service
    - status mapping: `201` created, `200` existing, `400` `invalid_json`,
      `422` `validation_failed`, `404` `not_found` with `book not found` or
      `proposal not found`, `500` `internal` (logged with the request id)
  - The response body is `Proposal`: `id`, `book_id`, and `proposed_by` as
    strings, `status`, `pitch` as a string or `null` (never omitted), and
    `created_at` as RFC 3339 UTC.
  - `main.go`: build `proposal.NewHandler(proposal.NewService(
    proposal.NewStore(pool)), logger, accounts.RequireAuth)` and call its
    `Register` from the existing register func.
  - **Done when:** `httptest` handler tests pass, using a stub `requireAuth`
    that injects an identity and a pass-through that injects none. They
    cover:
    - create returns 201 with the full body shape, including `"pitch":null`
      for `{}`
    - a duplicate returns 200 with a body equal to the first response (the
      original pitch and proposer, even when another caller sends a
      different pitch)
    - unknown field, trailing data, non-JSON, and empty bodies give 400
    - an over-long pitch and a `\u0000` pitch give 422
    - a book id of `0`, `-1`, `abc`, int64 overflow, or an unknown book gives
      404 `book not found`
    - GET returns 200 for an existing proposal, and 404 `proposal not found`
      for an unknown id, `0`, `-1`, `abc`, and overflow
    - a store error gives 500 `internal` on both routes
    - a missing identity gives 500 on both routes with no store call

    Existing `account` and `book` tests still pass.

- [x] **4. OpenAPI and final gate.**
  - `openapi.yaml`:
    - `/v1/books/{id}/proposals` `post` with `bearerAuth`, the `BookID`
      parameter, `201`/`200` -> `Proposal`, and `400`, `401`, `404`
      (`BookNotFound`), `422`, `500`. Its description says a book with an
      open proposal returns that proposal with `200` and writes nothing.
    - `/v1/proposals/{id}` `get` with `200` -> `Proposal`, and `401`, `404`
      (`ProposalNotFound`), `500`
    - components: a `ProposalID` parameter (worded like `BookID`), a
      `ProposalNotFound` response, `CreateProposalRequest`
      (`additionalProperties: false`, `pitch` optional, with trimming, the
      1,000-character limit, no NUL, and blank-means-none described), and
      `Proposal` (`status` as an enum of the three `proposal_status` values,
      `pitch` nullable)
    - the `pitch` description notes that it is member-entered plain text and
      that a UI must render it as text, not HTML
  - **Done when:** `gofmt -l .` prints nothing, and `go vet ./...` and
    `go test ./...` pass. If Docker Desktop is running, a live smoke test
    runs against `docker compose up --build`: sign up two members, add a book,
    propose it as member A with a pitch (201), propose it as member B with a
    different pitch (200, same id, A's pitch), GET the proposal (200), and
    propose a nonexistent book id (404). Record whether this smoke test was
    run and its result. It is the only evidence for the SQL conflict target
    and the foreign-key mapping.
  - **Evidence recorded during `/implement` (2026-11-26):**
    - `gofmt -l .` printed nothing; `go build ./...`, `go vet ./...`, and
      `go test -count=1 ./...` passed.
    - The live HTTP smoke test was **not run**. Docker Desktop was running,
      but the Compose `api` container was a 24-hour-old image, and
      `/implement` does not rebuild or start servers. The `## Try it now`
      steps cover it and remain to be run by a person.
    - SQL-level evidence instead: on a throwaway `postgres:17` container
      with the 00001 Up section applied, the `queries.sql` statements were
      run by hand. The first insert returned the row; a second insert for
      the same book from another user returned 0 rows; the open-proposal
      lookup returned the original with its pitch; a `NULL` pitch stored as
      null; a missing book id failed with `23503` on constraint
      `proposals_book_id_fkey` (the name `PgStore` matches); after the
      first proposal was set to `already_read`, the same book could be
      proposed again. sqlc 1.29 accepted the partial-index conflict target.
    - `openapi.yaml`: every `#/components/...` `$ref` resolves to a defined
      name (text check). No YAML parser was available offline.

## Files / areas

- `internal/proposal/` (new): `proposal.go`, `store.go`, `handler.go`,
  `queries.sql`, `proposaldb/` (generated), `proposal_test.go` (service + fake
  store), `handler_test.go`
- `sqlc.yaml`: third `sql` entry
- `main.go`: route registration
- `openapi.yaml`
- No migration. The `proposals` table, the `proposal_status` enum, and the
  `proposals_one_open_per_book` partial unique index already exist in
  `internal/database/migrations/00001_initial_schema.sql`.

## Data / contracts

Table `proposals` (existing): `id bigint identity`, `book_id bigint not null
-> books`, `proposed_by bigint not null -> users`, `status proposal_status not
null default 'reading_proposal'`, `pitch text` (nullable), `created_at
timestamptz default now()`. Partial unique index `proposals_one_open_per_book`
on `(book_id) where status = 'reading_proposal'`.

`POST /v1/books/{id}/proposals`, with `Authorization: Bearer <token>`:

```json
{ "pitch": "A novel you can read in any order." }
```

`201` new / `200` existing:

```json
{
  "id": "5",
  "book_id": "12",
  "proposed_by": "3",
  "status": "reading_proposal",
  "pitch": "A novel you can read in any order.",
  "created_at": "2026-11-26T18:00:00Z"
}
```

With no pitch, the field is present as `"pitch": null`.
`GET /v1/proposals/{id}` returns `200` with the same `Proposal` shape.

Errors use the existing shape `{"error":{"code","message"}}`:

| Status | Code | When |
|---|---|---|
| 400 | `invalid_json` | Not one JSON object (an empty body included), unknown field, trailing data, or over 64 KiB |
| 401 | `unauthenticated` | Missing, unknown, or revoked token (existing `RequireAuth`) |
| 404 | `not_found` | `book not found`: create with a book id that is not a positive integer or has no book. `proposal not found`: GET with an unknown or non-positive-integer id |
| 422 | `validation_failed` | `pitch must be at most 1000 characters`; `pitch must not contain NUL characters` |
| 500 | `internal` | Unexpected; logged with the request id |

Rules:

- The trusted actor is `account.Identity.UserID` from the session. The body
  never carries a user id. Removed members are already rejected by
  `RequireAuth`.
- Idempotency comes from the natural key: one `reading_proposal` per book,
  enforced by the database. Retries and concurrent proposals for the same
  book converge on one row.
- `status` values are the locked `proposal_status` enum names:
  `reading_proposal`, `currently_reading`, `already_read`. Feature 4 only
  creates `reading_proposal`.
- Why 1,000 runes: the user's choice. `pitch` is not indexed, so there is no
  btree limit. The limit is enforced in Go only, so it can change without a
  migration.

## Testing

- `go test ./...` (service tests in `internal/proposal/proposal_test.go`,
  handler tests in `internal/proposal/handler_test.go`, existing `account`,
  `api`, `book`, and `config` tests).
- Fakes are hand-written, and there is no DB in unit tests. The SQL conflict
  target, the `ErrNoRows` fallback, and the foreign-key mapping are covered
  only by the optional live smoke test in step 4. Do not claim they are tested
  otherwise.
- The race detector is not available locally (see `AGENTS.md`).
- Baseline at spec time (2026-11-26): `go build ./...`, `go vet ./...`, and
  `go test -count=1 ./...` pass on `master` at `aa4f26f`.

## Notes for the AI

- Mirror `internal/book` closely: the same handler shape, `requireAuth`
  injection, `writeServiceError` mapping, response helpers, and the test fakes
  (`withCaller`, `passThrough`, `newTestMux`, `serve`). Keep the duplication
  local rather than adding a shared package.
- Do not import `internal/book` from `internal/proposal`. The book's
  existence is checked by the foreign key, not by calling the book service.
- `pitch` is decoded as a plain `string`, so a missing field, `null`, and `""`
  all mean no pitch. The service turns the trimmed value into `*string`.
- The response's `pitch` must be `*string` without `omitempty`, so `null` is
  always present.
- `proposals_proposed_by_idx` already exists. Do not add an index or a
  migration.
- `blueprint/context/findings.md` has an uncommitted `/audit` update on
  `master`. Carry it onto the feature branch untouched; `/complete` handles
  the ledger.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":17359,"specSha256":"c080f8c0436d5d27d6c330657129629d84ce8b164e83139d57e5b92bac8f149c","branch":"refs/heads/feature/proposals","head":"e25bdfb98ccae63b29095cc23ba3b3c207d591dc","baseRef":"refs/heads/master","baseCommit":"aa4f26f28104b8127923cf676f05d6347bb7c72a","sourceTree":"25f3dcddb50f7679be5b550ecf87cd75d12eca4c","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** e25bdfb98ccae63b29095cc23ba3b3c207d591dc
**Base commit:** aa4f26f28104b8127923cf676f05d6347bb7c72a
**Base ref:** master
**Spec hash:** c080f8c0436d5d27d6c330657129629d84ce8b164e83139d57e5b92bac8f149c
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-26T20:25:25Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-26T20:27:08Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`: pass (equals Target commit)
- `git merge-base master HEAD`: pass (equals Base commit)
- `sha256sum blueprint/context/current-feature.md`: pass (equals Spec hash)
- `git status --porcelain=v1 --untracked-files=all`: pass (only `blueprint/context/findings.md` and `blueprint/context/review.md` differ)
- `gofmt -l .`: pass (no output)
- `go build ./...`: pass
- `go vet ./...`: pass
- `go test -count=1 ./...`: pass (account, api, book, config, proposal)
- `go test -race ./...`: unavailable (no cgo or C compiler on this machine)
- Live HTTP smoke test against `docker compose up --build`: unavailable (reviewer does not start servers)

### Evidence

- Reviewed the full `aa4f26f..e25bdfb` delta: `internal/proposal/{proposal,store,handler,queries.sql}`, both test files, `main.go`, `sqlc.yaml`, `openapi.yaml`, and the spec. Followed callers and dependencies into `internal/book`, `internal/api`, `account.RequireAuth`/`IdentityFrom`, `internal/server` route registration, and the `proposals` schema in `00001_initial_schema.sql`.
- Generated `internal/proposal/proposaldb` excluded from line-level review; `queries.sql.go` SQL, params (`pgtype.Text` for the `sqlc.narg` pitch), and scan order match `queries.sql` and the `proposals` table columns.
- Security: caller comes only from the session identity (`account.IdentityFrom`); the body cannot carry a user id (`DisallowUnknownFields`, tested). Both routes are wrapped in `requireAuth`. Queries are parameterized. Pitch is trimmed, capped at 1000 runes, and NUL-rejected before the store is called; 500 responses carry a fixed message. Club-wide read of any proposal is the spec's intended visibility.
- Correctness: `proposals_book_id_fkey` is Postgres's default name for the inline `book_id ... references books (id)`; FK checks are not suppressed by `ON CONFLICT DO NOTHING`; the conflict target `(book_id) where status = 'reading_proposal'` matches the partial unique index `proposals_one_open_per_book`, which also serves `GetOpenProposalForBook`. No route pattern overlaps the account, book, or server patterns.
- Tests: service tests cover blank/whitespace/trimmed pitch, 1000 and 1001 runes (ASCII and multibyte), NUL, duplicate keeping the original, error pass-through, and no store call on validation failure. Handler tests cover every Done-when case in step 3, including path-id-before-body order, duplicate body equality across callers, store error 500, and missing identity 500 with no store call. No skipped, focused, or placeholder tests.
- Spec step 4 records that the live smoke test was not run and records the builder's SQL-level evidence on a throwaway `postgres:17`.

### Findings

- F-13 [P3] open - Proposal store database calls run without a deadline (new; same drift as F-04 and F-11)
- F-12 [P3] open - re-examined, still open; Resolution note added
- No P0 or P1 finding is open or fixed.

### Remaining risk

- Race detector unavailable (`go test -race ./...` needs cgo; `CGO_ENABLED=0` here).
- Live HTTP smoke test not run by the builder or this reviewer. The `PgStore` path end to end (`ErrNoRows` fallback giving 200 with the same id, FK `23503` mapping to 404 `book not found`) has no automated test; the only evidence is the builder's hand-run SQL on a throwaway container. A mismatch would surface as 500s, not data loss.
- No database integration tests (not opted in), so the unit tests exercise the hand-written fake, not the SQL.
- `openapi.yaml` was not validated with a parser (none available offline); its new `$ref`s resolve by text inspection.

## Try it now

Run or do (Docker Desktop running and `.env` copied from `.env.example`; you rebuild and start the stack):

```
docker compose up --build
```

Then, in Git Bash:

```bash
signup() { curl -s -X POST localhost:8080/v1/users -H 'Content-Type: application/json' \
  -d "{\"email\":\"$1\",\"password\":\"secret\",\"display_name\":\"$2\"}" | sed 's/.*"token":"\([^"]*\)".*/\1/'; }
A=$(signup propose-a@example.com A); B=$(signup propose-b@example.com B)
BOOK=$(curl -s -X POST localhost:8080/v1/books -H "Authorization: Bearer $A" -H 'Content-Type: application/json' \
  -d '{"title":"Ficciones","author":"Jorge Luis Borges"}' | sed 's/.*"id":"\([0-9]*\)".*/\1/')
curl -s -w ' %{http_code}\n' -X POST localhost:8080/v1/books/$BOOK/proposals -H "Authorization: Bearer $A" \
  -H 'Content-Type: application/json' -d '{"pitch":"Short stories that fold back on themselves."}'
curl -s -w ' %{http_code}\n' -X POST localhost:8080/v1/books/$BOOK/proposals -H "Authorization: Bearer $B" \
  -H 'Content-Type: application/json' -d '{"pitch":"A different pitch"}'
curl -s -w ' %{http_code}\n' -X POST localhost:8080/v1/books/999999/proposals -H "Authorization: Bearer $A" \
  -H 'Content-Type: application/json' -d '{}'
```

Expected:

```
{"id":"N","book_id":"<BOOK>","proposed_by":"<A's id>","status":"reading_proposal","pitch":"Short stories that fold back on themselves.","created_at":"…"} 201
{"id":"N","book_id":"<BOOK>","proposed_by":"<A's id>","status":"reading_proposal","pitch":"Short stories that fold back on themselves.","created_at":"…"} 200
{"error":{"code":"not_found","message":"book not found"}} 404
```

(Ids depend on what your database already holds; the second line repeats the
first exactly. If these emails or this book already exist from an earlier run,
change them.)

This proves:

Proposing a book creates an open proposal with `201`; a second member proposing
the same book gets the existing proposal back with `200`, keeping the first
member's pitch and creating no second proposal; and an unknown book id answers
`404 book not found`. Running it also closes open finding F-14.
