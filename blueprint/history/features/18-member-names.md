# Feature: Member names

**From build-plan:** feature 18
**Build attempt:** 1
**Branch:** feature/member-names
**Status:** verified

## Goal

Responses that say who proposed a book and who attended a meeting carry that
member's display name next to their id, so a member's UI can show "Ana"
instead of "3" without one profile call per person. Only admins can list
members, so today a member's UI has no cheap way to resolve these ids.

## In scope

- `Proposal` gains `proposed_by_display_name`. It appears everywhere a
  proposal is returned: `createProposal`, `getProposal`, `voteForProposal`,
  `removeVote`, and each entry of `listLibrary`.
- `Attendance` gains `user_display_name`. It appears in `confirmAttendance`
  and in each item of `listAttendances`.
- The queries behind those responses, regenerated with sqlc.
- `openapi.yaml`: the two schemas.
- Tests in the three packages.

(The operation names above are the `operationId` values in `openapi.yaml`.)

## Out of scope

- A name for any other member id: `Book.created_by`, `Reading.created_by`,
  `Meeting.created_by`, `Attendance.confirmed_by`, `BookFile.uploaded_by`.
  The owner chose to add names only where a UI shows a person to everyone.
- Book titles next to book ids, and a list of all books. The owner dropped
  both from item 18: the library list already returns each book's title and
  author.
- Opening the member list to non-admins, or any new endpoint.
- Changing `Comment.author_display_name` or the `Profile` response.
- Feature 19.

## Decisions made by the owner (2026-12-01)

- Item 18 was narrowed from "Book list and names" to member names for the
  proposer and the attendee only.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] **1. Proposal name.** In `internal/proposal/queries.sql`, make
  `GetProposalWithVotes` also return the proposer's `display_name` by joining
  `users` on `p.proposed_by`, with no `deleted_at` filter. Regenerate with
  sqlc. Add `ProposedByName string` to `proposal.Proposal`, map it in the
  store, and add `proposed_by_display_name` to `proposalResponse`, right
  after `proposed_by`. Update the package's fake store and tests.
  **Done when:** `go test ./internal/proposal/` passes with route cases
  showing the field with the proposer's name on create (new proposal), on
  create that returns an existing open proposal (the original proposer's
  name, not the caller's), on get, on vote, and on unvote.

- [x] **2. Library name.** In `internal/library/queries.sql`, make
  `ListLibraryEntries` also return the proposer's `display_name` the same
  way. Regenerate with sqlc. Add the field to `library.Proposal`, map it, and
  add `proposed_by_display_name` to the library's `proposalResponse`, right
  after `proposed_by`. Update the fake store and tests.
  **Done when:** `go test ./internal/library/` passes with a case showing
  each entry's proposal carries its own proposer's name, for two entries
  proposed by different members.

- [x] **3. Attendance name.** In `internal/attendance/queries.sql`, make
  `CreateAttendanceIfAbsent`, `GetAttendance`, and `ListAttendancesByMeeting`
  also return the attendee's `display_name` (join `users` on
  `attendances.user_id`, no `deleted_at` filter; for the insert, select from
  a `with ... returning` CTE joined to `users`, as `CreateComment` does).
  Keep the "no row when already confirmed" behaviour of
  `CreateAttendanceIfAbsent` and the `order by user_id` of the list.
  Regenerate with sqlc. Add `UserName string` to `attendance.Attendance`, map
  it, and add `user_display_name` to `attendanceResponse`, right after
  `user_id`. Update the fake store and tests.
  **Done when:** `go test ./internal/attendance/` passes with cases showing
  the field with the attendee's name (not the confirming admin's) on a first
  confirm, on a repeated confirm, and on every item of the list.

- [x] **4. API reference.** In `openapi.yaml`, add
  `proposed_by_display_name` to the `Proposal` schema and `user_display_name`
  to the `Attendance` schema: type `string`, listed in `required`, with the
  description under Data / contracts and an example (`Ana`).
  **Done when:** `docker run --rm -v "${PWD}:/spec" redocly/cli lint
  /spec/openapi.yaml` reports the file valid with the same 4 warnings, and
  the reference still has 37 operations.

- [x] **5. Final gate.** Run `gofmt -l .` (no output), `go vet ./...`,
  `go build ./...`, and `go test ./...`. Confirm with `git diff --stat` that
  the generated diffs are limited to `internal/proposal/proposaldb/`,
  `internal/library/librarydb/`, and `internal/attendance/attendancedb/`.
  **Done when:** all four pass and no other generated package changed.

## Files / areas

- `internal/proposal/`: `queries.sql`, `proposaldb/` (generated), `store.go`,
  `proposal.go`, `handler.go`, tests
- `internal/library/`: `queries.sql`, `librarydb/` (generated), `store.go`,
  `library.go`, `handler.go`, tests
- `internal/attendance/`: `queries.sql`, `attendancedb/` (generated),
  `store.go`, `attendance.go`, `handler.go`, tests
- `openapi.yaml`

No migration, no new endpoint, no new package, no new dependency.

## Data / contracts

### New fields

| Schema | New field | Placed after | Value |
|---|---|---|---|
| `Proposal` | `proposed_by_display_name` | `proposed_by` | Display name of the member in `proposed_by` |
| `Attendance` | `user_display_name` | `user_id` | Display name of the member in `user_id` |

- Type: JSON string, always present, never `null` and never empty. Every
  proposal and attendance row has a non-null member id with a foreign key to
  `users`, and `users.display_name` is 1 to 60 characters after trimming.
- It is the member's **current** display name, read when the response is
  built. Nothing is stored on the proposal or attendance.
- A removed member keeps their name here, exactly as
  `Comment.author_display_name` already does. The id fields keep their
  existing note "who may since have been removed".
- Member-entered plain text: a UI must render it as text, never as HTML.
  The OpenAPI description says so, like the other member-entered fields.
- The name is of the proposer or the attendee, never of the caller and never
  of the confirming admin.

### Unchanged

- Every existing field, status code, error, order, and pagination rule.
  The change is additive: a client that ignores unknown fields is unaffected.
- Who may call each operation. Display names are already visible to every
  member through `getProfile` and comments, so no new information is exposed.
- `vote_count` and `voted` in the same queries.

### Queries

- Join `users` with a plain inner join on the member id. It cannot drop
  rows, because the foreign keys guarantee the user row exists and removed
  members are soft-deleted, not deleted.
- `GetOpenProposalForBook` and `CreateProposalIfAbsent` need no change if the
  store already returns its result through `GetProposalWithVotes`; verify
  this in `internal/proposal/store.go` and change them only if a response is
  built from their rows directly.

## Testing

- Each package's tests use a fake store. Give the fakes a way to hold member
  names and assert the new field by value in the route tests named in steps
  1 to 3.
- The changed SQL is not run by any automated test (true of every query in
  these packages). `/implement` checks each changed query once against the
  local database with `explain` if the database is up, reading no rows, and
  otherwise states plainly that the SQL was verified by reading only.
- Final gate: `gofmt -l .`, `go vet ./...`, `go build ./...`,
  `go test ./...`. Observed before this spec: build and tests pass on `main`
  at `4779a79`.

## Notes for the AI

- Follow the existing patterns: `comment` for the join and the CTE insert,
  each package's own response struct for the JSON field.
- The library and proposal packages each have their own `proposalResponse`;
  change both and keep their field order identical.
- Never hand-edit generated code; regenerate with
  `MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src" -w /src
  sqlc/sqlc:1.29.0 generate`.
- Do not add names for the out-of-scope ids, even where the same query makes
  it easy.
- Update `openapi.yaml` in the same change, as `AGENTS.md` requires.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":8501,"specSha256":"4684043c4dee1f2a691c098182ec856e86e4b020f44d3dff061f8a031b783d1f","branch":"refs/heads/feature/member-names","head":"f62eb6d5b980fcd30a5339df81a4a1d9f4263f3e","baseRef":"refs/heads/main","baseCommit":"4779a79ecbb7609643c0866f15d001d96a135d75","sourceTree":"6f52f84e4466737658bc0bc66661b7ec23ba50ce","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** f62eb6d5b980fcd30a5339df81a4a1d9f4263f3e
**Base commit:** 4779a79ecbb7609643c0866f15d001d96a135d75
**Base ref:** main
**Spec hash:** 4684043c4dee1f2a691c098182ec856e86e4b020f44d3dff061f8a031b783d1f
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-12-01T15:01:11Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-01T15:03:10Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`, `git merge-base main HEAD`, `git status --porcelain --untracked-files=all`, `sha256sum blueprint/context/current-feature.md`: pass (HEAD equals the target, the merge base with `main` equals the base, the spec hash matches, and only `blueprint/context/review.md` differed from the target)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test -count=1 -cover ./...`: pass (all 16 packages with tests; attendance 51.8%, library 75.3%, proposal 52.2%)
- `docker run --rm -v <repo>:/spec redocly/cli lint /spec/openapi.yaml`: pass (valid, 4 warnings, as the spec expects; 37 operations)
- Blueprint `run-state.mjs` activity helper: unavailable (not run; the reviewer was limited to writing the two evidence files)

### Evidence

- Read the full `4779a79..f62eb6d` delta: 24 files, of which 21 are code, SQL, generated code, tests, or `openapi.yaml`, and 3 are planning documents.
- The generated diff is limited to `attendancedb`, `librarydb`, and `proposaldb`, and each generated statement matches its `queries.sql`.
- Every route that returns a proposal goes through `GetProposalWithVotes` (`internal/proposal/store.go:108`, `:127`, `:178`), so `CreateProposalIfAbsent` and `GetOpenProposalForBook` needed no change, as the spec said to verify.
- Each name join is an inner join on a `not null` foreign key to `users` (`00001_initial_schema.sql:96`, `:170`), and no query hard-deletes a user, so no row can be dropped. `display_name` is `not null` with a 1-60 length check, so the field is never null or empty.
- The joined alias is the proposer or the attendee in all five queries, never the caller or `confirmed_by`. `TestProposerNameRoutes` and the exact-body attendance route tests assert this by value.
- `CreateAttendanceIfAbsent` as a CTE still yields no row on a conflict, so `PgStore.Confirm` keeps its already-confirmed path and awards no second XP.
- Security: no new route, no change to who may call any route, and no new information (display names are already visible to every member through the profile and comments). `openapi.yaml` marks both fields as member-entered plain text.
- Performance: one primary-key lookup on `users` per returned row; no new statement, lock, or transaction.
- `openapi.yaml`: both fields are in `required`, typed `string`, placed after their id field; the `Proposal` and `Attendance` schemas are the only definitions, referenced by every operation that returns them (including `LibraryEntry.proposal`).
- No skipped, focused, or placeholder tests in the three packages.

### Findings

- F-47 [P3] open (new): the member-name joins have no automated or recorded run, and the spec's promised `explain`-or-reading-only note is missing
- F-17 [P3] open (re-examined, unchanged): `Service.Create` comment still says a duplicate returns the proposal unchanged
- F-22 [P3] open (re-examined, unchanged): proposal fake store comment still says Feature 7 is in the future
- F-26 [P2] open (re-examined, slightly wider): attendance award and reversal transactions never executed through `PgStore`; the insert they centre on was rewritten here
- F-27 [P3] open (re-examined, unchanged): attendance store calls run without a deadline
- No P0 or P1 finding is `open` or `fixed`. No finding was closed.

### Remaining risk

- The changed SQL was verified by reading only. The reviewer did not start the server, rebuild any container, or query the database, and the spec records no run by the builder either (F-47).
- `go test -race ./...`: unavailable on this machine (no cgo); the change adds no goroutine or shared state.
- The real combined route registration was not executed (the binary was not started); this feature adds no route.
- Blueprint `run-state.mjs` activity helper: not run, so the dashboard shows no reviewer activity for this pass.
- Reviewer adapter, model, and fresh-context identity are declared metadata, not proof.

## Try it now

Run or do:

Rebuild the local stack, log in with an account that exists in your local database, and list who proposed each open proposal (PowerShell, Docker Desktop running; put your own email and password in the second line):

```powershell
docker compose up --build -d
$s = Invoke-RestMethod -Method Post http://localhost:8080/v1/sessions -ContentType application/json -Body '{"email":"<your email>","password":"<your password>"}'
(Invoke-RestMethod "http://localhost:8080/v1/library?status=reading_proposal" -Headers @{ Authorization = "Bearer $($s.token)" }).entries.proposal | Select-Object proposed_by, proposed_by_display_name
```

Expected:

One row per open proposal, with the proposer's id and their display name:

```text
proposed_by proposed_by_display_name
----------- ------------------------
<id>        <that member's display name>
```

If your local database has no open proposal, the output is empty; use `status=currently_reading` or `status=already_read` in the third line instead.

This proves:

The running server returns the proposer's display name next to `proposed_by` in the library list.
