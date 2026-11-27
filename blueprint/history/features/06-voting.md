# Feature: Voting

**From build-plan:** feature 6
**Build attempt:** 1
**Branch:** feature/voting
**Status:** verified

## Goal

Members vote or unvote on open proposals (`reading_proposal`), and every
proposal shows its vote count and whether the caller voted. Proposing a book
counts as voting for it: the proposer's vote is added when a proposal is
created, and a duplicate proposal is recorded as the caller's vote (the rule
Feature 4 deferred to this feature).

Decisions taken during `/feature` (user-confirmed 2026-11-27):

- **Self-vote on create:** a new proposal (`201`) includes the proposer's vote,
  written in the same transaction as the proposal and its XP award. A new
  proposal starts with `vote_count` 1.
- **Where counts appear:** the `Proposal` object gains `vote_count` (integer)
  and `voted` (boolean, the caller's own vote). Every endpoint that returns a
  Proposal includes them. The new fields are additive. Every existing field
  keeps its meaning, and the `201`/`200` status semantics of
  `POST /v1/books/{id}/proposals` do not change.

Decisions taken while writing this spec (reversible, recorded for review):

- **Routes:** `PUT /v1/proposals/{id}/vote` and `DELETE /v1/proposals/{id}/vote`,
  following the `PUT`/`DELETE /v1/users/{id}/admin` pattern. Both are
  idempotent and return `200` with the Proposal.
- **Closed proposals:** the overview limits voting *and* unvoting to
  `reading_proposal` proposals. On a closed proposal both return `409`
  `voting_closed`, which freezes the tally once an admin picks the book.
- **Count rule:** `vote_count` counts the proposal's votes from members who are
  not removed (`users.deleted_at is null`). This is the same rule as the
  `proposal_vote_counts` view, applied to a proposal in any status, so a
  picked or read proposal shows its final tally. The view itself covers only
  `reading_proposal`, so it is not used here.

## In scope

- `PUT /v1/proposals/{id}/vote`: any authenticated member. No request body is
  read.
  - `{id}` must be a positive int64. Anything else gives `404` `proposal not
    found`. An id with no proposal also gives `404` `proposal not found`.
  - On a `reading_proposal`: records the caller's vote. Returns `200` with the
    Proposal, `voted: true`. If the caller already voted, nothing changes and
    the response is the same.
  - On a `currently_reading` or `already_read` proposal: `409`
    `voting_closed`, message `voting is closed for this proposal`. Nothing is
    written.
- `DELETE /v1/proposals/{id}/vote`: any authenticated member. The id and
  closed-proposal rules are the same as for `PUT`, and the `404` check comes
  before the `409` check.
  - On a `reading_proposal`: removes the caller's vote. Returns `200` with
    the Proposal, `voted: false`. If the caller had not voted, nothing changes
    and the response is the same.
  - The proposer may unvote their own proposal. Its count can reach 0. The
    proposal stays open, since proposals are never withdrawn.
- `POST /v1/books/{id}/proposals` (changed):
  - `201`: the proposal, its XP award, and the proposer's vote are written in
    one transaction. The response has `vote_count: 1, voted: true`.
  - `200` duplicate: the caller's vote on the existing open proposal is
    recorded in the same transaction, unless it is already there (for example
    the proposer re-posting, or a retry). It still writes no proposal, no
    pitch, and no XP. The response carries the updated `vote_count` and
    `voted: true`.
  - Validation, `404`, and status-code behavior are unchanged.
- `GET /v1/proposals/{id}` (changed): the response includes `vote_count` and
  `voted` for the caller, for a proposal in any status.
- Voting earns no XP. The overview's XP rules are only `proposal_created` and
  `attendance_confirmed`.
- `openapi.yaml`: both vote operations, a `VotingClosed` response, the two new
  required `Proposal` properties, and updated descriptions on the POST and GET
  proposal operations.

## Out of scope

- Picking, finishing, or directly adding a reading (Feature 7). Nothing moves
  a proposal out of `reading_proposal` yet, so `409 voting_closed` can only be
  triggered by a fake store in unit tests or by a manual SQL status change.
- Listing proposals, or sorting them by votes (Feature 8, Library).
- Listing who voted for a proposal. No requirement names it.
- XP for voting, or for being voted for.
- Backfilling proposer votes on proposals created before this feature. The
  only such rows are local development data. A local database can be wiped
  with `docker compose down -v`.
- Any schema migration. `votes` and its indexes already exist in
  `00001_initial_schema.sql`.

## Build loop

`workflow.stepReview` is `feature`. Build all steps, then stop once for review
before `/check`. `workflow.checkpointCommits` is `disabled`, so do not commit
between steps. `/complete` creates the single feature commit on
`feature/voting`.

After each step, run `gofmt -l .` (expect no output), `go vet ./...`, and
`go test ./...`. A step is done only when all three pass.

## Build steps

- [x] **1. Vote counts on Proposal, and votes written on create and duplicate**
  - `internal/proposal/queries.sql`:
    - Add `GetProposalWithVotes :one` (args `id`, `caller_id`). It returns the
      proposal columns plus `vote_count`, a scalar subquery
      `count(*)` over `votes v join users u on u.id = v.user_id and
      u.deleted_at is null where v.proposal_id = p.id`, and `voted`,
      `exists (select 1 from votes where proposal_id = p.id and user_id =
      caller_id)`. Use explicit columns.
    - Add `InsertVote :exec`: `insert into votes (proposal_id, user_id) values
      (...) on conflict (proposal_id, user_id) do nothing`.
    - Add `for share` to `GetOpenProposalForBook`. The duplicate path then
      holds the open proposal's row lock until commit, so a later status change
      (Feature 7) cannot slip in between the lookup and the vote insert.
  - Regenerate with sqlc (Docker Desktop must be running; command in
    `AGENTS.md`) and commit the generated `proposaldb` output. Check the
    generated types: `vote_count` should be `int64` and `voted` `bool`. If
    sqlc types the subquery count as `interface{}` or a nullable type, add an
    explicit cast (`::bigint`) in the SQL. Do not hand-edit the generated code.
  - `proposal.go`: add `VoteCount int64` and `Voted bool` to `Proposal`
    (`Voted` is relative to the caller). Change `Store.Get` and `Service.Get`
    to take the caller's id. Update the `FindOrCreate` doc comment: it also
    records `proposedBy`'s vote on the returned proposal.
  - `store.go` `FindOrCreate`:
    - Created branch: after the XP award, `InsertVote(row.ID, proposedBy)`.
    - Conflict branch: after `GetOpenProposalForBook`,
      `InsertVote(row.ID, proposedBy)`.
    - Both branches: before commit, read the result back with
      `GetProposalWithVotes(row.ID, proposedBy)` inside the transaction, so
      the response matches what is committed. Convert with a mapper
      next to `toProposal`. The conflict path's comment changes because the
      transaction now writes as well as reads.
  - `store.go` `Get`: use `GetProposalWithVotes`, mapping no rows to
    `ErrNotFound`.
  - `handler.go`: add `VoteCount int64 \`json:"vote_count"\`` and
    `Voted bool \`json:"voted"\`` to `proposalResponse`. Pass the caller's id
    to `Service.Get`.
  - Tests:
    - Update the fake store in `proposal_test.go` to track votes as a set of
      `(proposal, user)` pairs, and to fill `VoteCount`/`Voted` the way the SQL
      does.
    - Service tests: a new proposal comes back with `VoteCount` 1 and
      `Voted` true. A second member's duplicate raises the count to 2 and
      keeps the original pitch and proposer. The proposer re-posting leaves the
      count at 1. `Get` reports `Voted` per caller.
    - Handler tests: the `201` and `200` bodies include `vote_count` and
      `voted`. `GET` reports `voted: false` for a member who did not vote.
  - `openapi.yaml`: add `vote_count` (integer, minimum 0, "votes from members
    who are not removed; frozen once the proposal leaves `reading_proposal`")
    and `voted` (boolean, "whether the caller has voted") to the `Proposal`
    properties and `required`. Update the POST description: a new proposal
    includes the proposer's vote, a `200` duplicate records the caller's vote,
    and neither vote earns XP.
  - **Done when:** `go test ./...` passes with the tests above.
    `POST /v1/books/{id}/proposals` returns `vote_count`/`voted` on `201`
    (1/true) and on `200`, where a second member's duplicate gives a count of
    2. `GET /v1/proposals/{id}` returns both fields. gofmt and vet are clean.

- [x] **2. Vote and unvote endpoints**
  - `internal/proposal/queries.sql`:
    - Add `GetProposalStatusForShare :one`: `select status from proposals
      where id = $1 for share`.
    - Add `DeleteVote :exec`: `delete from votes where proposal_id = $1 and
      user_id = $2`.
    - Regenerate with sqlc.
  - `proposal.go`:
    - Add `ErrVotingClosed = errors.New("voting is closed for this
      proposal")`.
    - Add store methods `Vote(ctx, proposalID, userID) (Proposal, error)` and
      `Unvote(ctx, proposalID, userID) (Proposal, error)`, both returning
      `ErrNotFound` or `ErrVotingClosed`.
    - Add `Service.Vote(ctx, callerID, proposalID)` and
      `Service.Unvote(ctx, callerID, proposalID)`. Each wraps the store error
      with `%w`, like `Get`.
  - `store.go`: `Vote` and `Unvote` share one helper that takes the write as
    a parameter. In one transaction it runs:
    1. `GetProposalStatusForShare`. No rows gives `ErrNotFound`.
    2. A status other than `reading_proposal` gives `ErrVotingClosed`.
    3. `InsertVote` or `DeleteVote`.
    4. `GetProposalWithVotes(proposalID, userID)`.
    5. Commit.

    The `FOR SHARE` lock blocks a concurrent status `UPDATE` until commit, so a
    vote can never land on a proposal that has already left
    `reading_proposal`. Concurrent votes from different members do not block
    each other (share locks are compatible). A same-member race is absorbed
    by `on conflict do nothing` or by deleting zero rows.
  - `handler.go`: register `PUT /v1/proposals/{id}/vote` and
    `DELETE /v1/proposals/{id}/vote` behind `requireAuth`. Each handler gets
    the identity (missing identity gives `500`, as today), parses `{id}` with
    `pathID` (invalid gives `404` `proposal not found`), calls the service,
    and writes `200` with `toProposalResponse`. Neither handler reads the body.
    `writeServiceError` maps `ErrVotingClosed` to `409` code
    `voting_closed` with the error's text as the message.
  - Tests:
    - Fake store: implement `Vote`/`Unvote` with the same not-found and closed
      rules. Allow the fake to hold a closed-status proposal.
    - Service tests, table-driven:
      - Voting adds the vote, and a second vote by the same member is
        idempotent.
      - Unvoting removes it, and unvoting without a vote is idempotent.
      - The proposer can unvote down to 0.
      - An unknown id gives `ErrNotFound`.
      - A closed proposal gives `ErrVotingClosed` for both operations.
      - Store errors pass through.
    - Handler tests:
      - `PUT` returns `200` with `voted: true`, and `DELETE` returns `200` with
        `voted: false`.
      - Ids `0`, `-1`, `abc`, and an overflowing id give `404` without a store
        call.
      - An unknown proposal gives `404` `proposal not found`.
      - A closed proposal gives `409` `voting_closed`.
      - A store error gives `500` `internal`.
      - A missing identity gives `500` with no store call.
  - `openapi.yaml`: add `/v1/proposals/{id}/vote` with `put` and `delete`
    (bearer auth, `ProposalID` parameter). Responses are `200` Proposal, `401`,
    `404` `ProposalNotFound`, `409` `VotingClosed`, and `500`. Add the
    `VotingClosed` response ("The proposal is no longer `reading_proposal`;
    votes are frozen. Error code: `voting_closed`."). Descriptions state
    idempotency, that the proposer's own vote can be removed, and that no XP
    is earned.
  - **Done when:** `go test ./...` passes with the tests above. Both routes
    return the Proposal with an updated `vote_count`/`voted`. A repeated `PUT`
    or `DELETE` gives the same `200` body. Invalid or unknown ids give `404`,
    and a closed proposal gives `409` `voting_closed`. gofmt and vet are
    clean, and `openapi.yaml` documents both operations.

- [x] **3. Live check against Postgres**
  - With Docker Desktop running, start `docker compose up --build` and use
    curl or PowerShell `Invoke-RestMethod`:
    1. Sign up two members and add a book. Member A proposes it: `201`,
       `vote_count` 1. Member B proposes the same book: `200`, `vote_count` 2,
       `voted` true.
    2. B unvotes: `vote_count` 1, `voted` false. B votes twice: both `200`,
       `vote_count` 2.
    3. A `GET` as A shows `voted` true.
    4. In psql, set the proposal's status to `already_read`. `PUT` and
       `DELETE` then give `409` `voting_closed`, and `GET` still shows the
       frozen count. Afterwards, revert the status or wipe with
       `docker compose down -v`.
    5. Soft-delete member B in psql (`update users set deleted_at = now()`).
       Restore `reading_proposal` first if needed. `GET` as A shows the count
       dropping by B's vote.
    6. Check in psql that the `xp_events` count did not change on any vote
       operation.
  - Record the commands and observed results in this spec's Notes. This is
    the only evidence for the SQL (the subquery count, `FOR SHARE`, and
    `on conflict`). If Docker is unavailable, say so, and do not claim the
    SQL was verified.
  - **Done when:** each check above was observed against a real Postgres (or
    its absence is recorded), and `gofmt -l .`, `go vet ./...`, and
    `go test ./...` all pass.

## Files / areas

- `internal/proposal/queries.sql`: new queries `GetProposalWithVotes`,
  `InsertVote`, `DeleteVote`, `GetProposalStatusForShare`; `for share` on
  `GetOpenProposalForBook`.
- `internal/proposal/proposaldb/*`: regenerated by sqlc only.
- `internal/proposal/proposal.go`: `Proposal` fields, `ErrVotingClosed`,
  `Store` interface, `Service.Get`/`Vote`/`Unvote`.
- `internal/proposal/store.go`: votes in `FindOrCreate`, `Get` with counts, and
  `Vote`/`Unvote`.
- `internal/proposal/handler.go`: two routes, response fields, 409 mapping.
- `internal/proposal/proposal_test.go`, `internal/proposal/handler_test.go`.
- `openapi.yaml`.
- Not touched: `main.go` (the proposal handler already registers its own
  routes), migrations, `internal/xp`.

## Data / contracts

- **Table `votes`** (existing): PK `(proposal_id, user_id)` and `created_at`
  (DB default). A vote is an insert and an unvote is a delete. Rows are kept
  when a member is removed or the proposal leaves `reading_proposal`.
- **Proposal JSON** (all Proposal responses):
  `{id, book_id, proposed_by, status, pitch, created_at, vote_count, voted}`.
  `vote_count` is a JSON integer of 0 or more (unlike ids, which are strings),
  and `voted` is a boolean for the authenticated caller. Both are always
  present.
- **Routes:**
  - `PUT /v1/proposals/{id}/vote` and `DELETE /v1/proposals/{id}/vote` return
    `200` Proposal, or `401` `unauthenticated` (middleware), `404` `not_found`
    `proposal not found`, `409` `voting_closed` `voting is closed for this
    proposal`, or `500` `internal`.
  - Errors use the existing `{"error":{"code","message"}}` shape.
- **Actor:** the voter is always the session's `account.Identity.UserID`.
  There is no client-supplied user id. Removed members cannot authenticate,
  and their past votes stop counting.
- **Atomicity:**
  - Create: proposal, XP award, and proposer vote in one transaction.
  - Duplicate: the row-locked lookup and the caller's vote in one transaction.
  - Vote and unvote: the status check under `FOR SHARE`, the write, and the
    read-back in one transaction.
- **Idempotency:** repeated `PUT`, `DELETE`, or duplicate `POST` requests
  converge on the same state and the same body.

## Testing

- `go test ./...`, the repository's only test command. Unit tests use the
  hand-written fake store. There is no database in unit tests.
- SQL behavior (count rule, locks, conflict handling) is not covered by unit
  tests. Step 3's live check is its evidence and must be reported as run or
  not run.
- No browser tests (no UI and no Browser tests command).

## Notes for the AI

- Follow the existing proposal-package patterns: `pathID`, `writeNotFound`,
  `internalError`, the identity check, `api.WriteJSON`/`api.WriteError`, and
  `defer tx.Rollback(ctx)` right after begin.
- Keep driver errors in the store. The service and handler only see
  `ErrNotFound`, `ErrBookNotFound`, `ErrVotingClosed`, and
  `*ValidationError`.
- `vote_count` and `voted` are computed per request and never stored.
- The "revisit in Feature 7" comment in `FindOrCreate`'s conflict branch
  stays. `for share` narrows the race, but a status change committed before
  the lookup still gives no rows (an existing `500` path) until Feature 7
  decides otherwise.
- Feature 4's spec said the duplicate response shape would not change. The
  user approved the additive `vote_count`/`voted` fields on 2026-11-27, so
  that note is superseded only for those two fields.

### Build evidence (2026-11-27)

- sqlc 1.29 generated `GetProposalWithVotesRow.VoteCount int64` and
  `Voted bool` (with the `::bigint`/`::boolean` casts) and accepted
  `for share` on both lookups. The unused `GetProposal` query was removed
  because `Get` now uses `GetProposalWithVotes`.
- Final gate: `gofmt -l .` printed nothing, and `go vet ./...`,
  `go build ./...`, and `go test ./...` all passed.
- Live check: with user approval, the api container was rebuilt with
  `docker compose up -d --build api` against the running local Postgres 17,
  and the scratchpad script `smoke.sh` ran with throwaway
  `smoke-*@example.test` members. Observed:
  1. A's `POST` returned `201` with `vote_count` 1 and `voted` true. B's
     duplicate returned `200` with `vote_count` 2 and `voted` true, keeping
     A's pitch and `proposed_by`.
  2. B's `DELETE` gave 1/false, then two `PUT` calls each gave 2/true. An
     `abc` id and an unknown id gave `404` `proposal not found`.
  3. `GET` as A returned 2/true.
  4. With the status set to `already_read` in psql, `PUT` and `DELETE`
     returned `409` `voting_closed`, and `GET` showed the frozen 2/true. The
     status was then restored to `reading_proposal`.
  5. After B was soft-deleted, `GET` as A showed `vote_count` 1. Both
     `votes` rows remain.
  6. `xp_events` grew by exactly 1 (the new proposal's award). The duplicate
     and all vote operations wrote none.
- The script's first run had a parsing bug in its own id extraction. Its
  psql updates failed harmlessly, and it left one extra throwaway proposal
  (book 1) in the local database. The second run above is the evidence.
- Not exercised live: concurrent requests (the `FOR SHARE` blocking
  behavior). That rests on Postgres row-lock semantics and is not tested.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":19192,"specSha256":"993dccc02622994194f141fc7809bfbca092c590e4d9f70a836d85c59f147932","branch":"refs/heads/feature/voting","head":"b36b90a07305d50d85f6e39b63067e44a03ce314","baseRef":"refs/heads/master","baseCommit":"4529f48908fc2b33803fffca1a8763cb9c387644","sourceTree":"68559c7ab2760a92667aaa53383ca383311d92d7","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** b36b90a07305d50d85f6e39b63067e44a03ce314
**Base commit:** 4529f48908fc2b33803fffca1a8763cb9c387644
**Base ref:** master
**Spec hash:** 993dccc02622994194f141fc7809bfbca092c590e4d9f70a836d85c59f147932
**Prepared by:** claude
**Builder model:** claude-opus-5-5
**Requested reviewer:** claude
**Requested model:** claude-opus-5-5
**Requested execution:** automatic
**Requested at:** 2026-11-27T04:16:32Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-opus-5-5
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-27T11:33:56Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `go build ./...`: pass
- `go vet ./...`: pass
- `gofmt -l .`: pass (no output)
- `go test ./...`: pass
- `go test -count=1 ./internal/proposal/ ./internal/xp/`: pass
- `go test -race ./...`: unavailable (CGO_ENABLED=0, no C compiler)
- `docker run ... sqlc/sqlc:1.29.0 generate`: unavailable (Docker not started for review)
- `docker compose up --build` live check: unavailable (Docker and database not started for review)

### Evidence

- Pre-review: HEAD, `git merge-base master HEAD`, and the raw-byte SHA-256 of current-feature.md match the request. The only path differing from the target was `blueprint/context/review.md`. The spec is tracked, so there is no snapshot.
- Read the full delta: `internal/proposal/{handler.go,proposal.go,store.go,queries.sql,proposaldb/queries.sql.go}`, both test files, `openapi.yaml`, and the spec. Checked them against `00001_initial_schema.sql` (votes PK, `users.deleted_at`, `proposal_vote_counts`), `00002_sessions.sql` (removed members cannot authenticate), and the coding standards.
- Security: the voter is always `account.Identity.UserID`. All four routes sit behind `requireAuth`, no body is read, and only the caller's own `voted` and an aggregate count are exposed. SQL is parameterized through sqlc.
- Concurrency (by inspection): `FOR SHARE` on the status read and the duplicate lookup conflicts with a status `UPDATE` and is compatible with other votes. The vote insert's FK checks take compatible key-share locks. No lock-order cycle was found among FindOrCreate, Vote, and Unvote.
- The generated `proposaldb` code matches `queries.sql` (column order, `$1` caller / `$2` id binding, `int64`/`bool` types). The removed `GetProposal` has no remaining caller, and the build passes.
- Tests cover the spec's listed service and handler cases. Argument-order swaps between the service and store layers would fail `TestGet` and `TestVoteAndUnvote`, because they use distinct caller and proposal ids.
- No skipped, focused, or placeholder tests were found.

### Findings

- F-17 [P3] open (new): stale `Service.Create` doc comment
- Re-examined, still open: F-12 [P3], F-13 [P3], F-14 [P3]
- No P0 or P1 finding is open or fixed

### Remaining risk

- `go test -race ./...` unavailable on this machine (no cgo)
- sqlc regeneration not re-run by the reviewer (needs Docker). The generated code was compared with `queries.sql` by hand.
- No live Postgres or HTTP check by the reviewer. The SQL count rule, `FOR SHARE`, and `on conflict` rest on the builder's recorded live check plus inspection.
- Concurrent `FOR SHARE` blocking was never exercised (spec Notes). It relies on Postgres row-lock semantics.
- `golangci-lint` is not configured, so no lint signal exists
- Open P3 drift carried forward: database calls run without a deadline (F-13), and the PgStore 404-book and null-pitch paths have no HTTP evidence (F-14)

## Try it now

Run or do (Docker Desktop running and `.env` copied from `.env.example`; you rebuild and start the stack):

```
docker compose up --build
```

Then, in Git Bash:

```bash
signup() { curl -s -X POST localhost:8080/v1/users -H 'Content-Type: application/json' \
  -d "{\"email\":\"$1\",\"password\":\"secret\",\"display_name\":\"$2\"}" | sed 's/.*"token":"\([^"]*\)".*/\1/'; }
votes() { sed 's/.*\("vote_count":[0-9]*,"voted":[a-z]*\).*/\1/'; }
A=$(signup vote-a@example.com Vote-A); B=$(signup vote-b@example.com Vote-B)
BOOK=$(curl -s -X POST localhost:8080/v1/books -H "Authorization: Bearer $A" -H 'Content-Type: application/json' \
  -d '{"title":"Rayuela","author":"Julio Cortazar"}' | sed 's/.*"id":"\([0-9]*\)".*/\1/')
P=$(curl -s -X POST localhost:8080/v1/books/$BOOK/proposals -H "Authorization: Bearer $A" \
  -H 'Content-Type: application/json' -d '{}' | sed 's/.*"id":"\([0-9]*\)".*/\1/')
curl -s -X PUT localhost:8080/v1/proposals/$P/vote -H "Authorization: Bearer $B" | votes; echo
curl -s -X PUT localhost:8080/v1/proposals/$P/vote -H "Authorization: Bearer $B" | votes; echo
curl -s -X DELETE localhost:8080/v1/proposals/$P/vote -H "Authorization: Bearer $B" | votes; echo
```

Expected:

```
"vote_count":2,"voted":true
"vote_count":2,"voted":true
"vote_count":1,"voted":false
```

(If these emails or this book already exist from an earlier run, change them.)

This proves:

A new proposal starts with the proposer's own vote, a second member's vote
raises the count to 2, repeating the vote changes nothing, and unvoting drops
the count back to 1 for that caller.
