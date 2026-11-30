# Feature: API reference review

**From build-plan:** feature 15
**Build attempt:** 1
**Branch:** feature/api-reference-review
**Status:** verified

## Goal

`openapi.yaml` becomes a reference the future UI developer can trust and
read in one pass: every endpoint is there, every answer the server can give
is listed, and the same thing is described the same way everywhere. The
reference is corrected to match what the server does today.

## In scope

- Compare all 36 registered routes with `openapi.yaml` and correct the file
  wherever it is missing something, is wrong, or describes the same thing in
  two ways.
- A conventions section at the top of the file: authentication, ids,
  timestamps, the error shape, a table of every error code, pagination, and
  the order in which a request is checked.
- A `tags` group and a unique `operationId` for every operation.
- Paths ordered by group, so an area's operations sit together.
- Shared parameters, responses, and schemas used the same way throughout.
- A written list of behaviour differences between endpoints that the review
  finds, reported to the owner (see "Behaviour differences").

## Out of scope

- **Any change to what an endpoint does.** No Go file changes in this
  feature: no handler, service, query, status code, message, or field is
  touched. A behaviour difference is reported, never repaired here; each
  repair the owner wants is a later `/fix`.
- CORS. The overview lists it, but the UI's origin is still unknown and no
  build-plan item covers it.
- GitHub Actions, a Dockerfile change, or any deployment work.
- A production entry under `servers` (the production URL is not decided),
  and a new `info.version`; it stays `0.1.0`.
- Serving the reference over HTTP, a documentation site, generated clients,
  or a committed linter, script, or test for the file.
- New endpoints, and renaming any path, field, or error code.

## Build loop

`workflow.stepReview` is `feature`: build every step in order, then present
one review packet. `workflow.checkpointCommits` is `disabled`: no checkpoint
commits. `/complete` makes the single feature commit.

## Build steps

- [x] **1. Inventory and file-wide conventions.**
  - List the routes registered in the Go code (`mux.Handle` patterns in
    `internal/**/handler.go` and `internal/server/server.go`) and the
    operations in `openapi.yaml`; fix any route without an operation or
    operation without a route.
  - Rewrite `info.description` as the conventions section defined under
    "Conventions section".
  - Add the top-level `tags` list and give every operation its `tags` entry
    and `operationId` from "Groups and operation ids".
  - Reorder `paths` by group in the order of that table; inside a group keep
    collection paths before item paths. Moving a block must not change its
    content.
  - Rename the shared response `NotFound` to `MemberNotFound` and update
    every reference to it.
  - **Done when:** the route list and the operation list are equal (36
    each); every operation has exactly one tag and a unique `operationId`;
    the file parses as YAML; `git diff` for moved blocks shows no content
    change other than the added `tags` and `operationId` lines.

- [x] **2. Health, Accounts, and Members operations.** Apply the
  "Per-operation checklist" to the 10 operations of these groups, reading
  each handler, its service errors, and its tests.
  - **Done when:** each of the 10 operations lists exactly the statuses its
    handler can answer, with the right error code for each, and passes every
    line of the checklist.

- [x] **3. Books, Proposals, Readings, and Library operations.** The same
  for these 10 operations. State in `startReading` and any other admin route
  that reads a JSON body whether invalid JSON is answered before the admin
  check, as the code does it.
  - **Done when:** as in step 2, for these 10 operations.

- [x] **4. Meetings, Attendance, Comments, Ratings, and Book files
  operations.** The same for these 16 operations. State in `uploadBookFile`
  that a malformed book id or an unknown format is answered with `404`
  before the admin check, so a member can get `404` and not `403` there.
  - **Done when:** as in step 2, for these 16 operations.

- [x] **5. Schemas.** Apply the "Schema checklist" to every schema under
  `components.schemas`, reading each handler's request and response structs.
  - **Done when:** every schema matches its Go struct field for field (name,
    JSON type, required or optional, nullable or not) and passes every line
    of the checklist; no schema is unused.

- [x] **6. Validate the file and collect the differences.**
  - Parse the file with `mikefarah/yq:4` in Docker.
  - Check that every `$ref` in the file points at a component that exists
    and that every shared parameter, response, and schema is referenced at
    least once (a throwaway script outside the repository is fine).
  - Lint it as OpenAPI 3.1 with a published linter image in Docker (for
    example `redocly/cli lint`); fix errors, and fix warnings unless a
    warning asks for something out of scope. If no linter image can be
    pulled, say so in the packet and do not claim a lint pass.
  - Run `gofmt -l .`, `go vet ./...`, `go build ./...`, and `go test ./...`.
  - Write the "Behaviour differences" list for the review packet.
  - **Done when:** the YAML parse succeeds, no `$ref` is dangling, no
    component is unused, the linter result is recorded truthfully, the four
    Go commands pass, `git status` shows `openapi.yaml` as the only changed
    product file, and the differences list is in the packet (or says that
    none were found).

## Files / areas

- `openapi.yaml` - the only product file that changes.
- Read only: `internal/*/handler.go` (routes, request and response structs,
  `writeServiceError`), the service files for their error values and input
  rules, `internal/api/` (JSON decoding, error writing, request id),
  `internal/server/` (health routes, unknown-route and panic answers), the
  handler tests, and `main.go`.

## Data / contracts

### The rule for every correction

The code is the truth. Where the file and the code disagree, the file
changes. Where two endpoints behave differently in the same situation, the
file describes each one as it is, and the difference goes on the list.

### Conventions section (`info.description`)

Short paragraphs, in this order, each stating what the code does:

1. **Authentication.** Which four operations are public (`getHealth`,
   `getReadiness`, `signUp`, `logIn`); every other one needs
   `Authorization: Bearer <token>`. Members and admins; an admin-only
   operation says so in its description and lists `403`.
2. **Ids and timestamps.** Ids are strings of digits in JSON and in paths;
   a path id that is not a positive integer is a `404`. Timestamps are RFC
   3339 in UTC. Note any JSON number that is not an id (for example
   `size_bytes`, scores, counts, XP).
3. **Request bodies.** JSON bodies: one object, no unknown fields, no
   trailing data, size limit; otherwise `400 invalid_json`. The one non-JSON
   body (`uploadBookFile`).
4. **Errors.** The one error shape, that `code` is stable and `message` is
   safe to show, and a table of every error code with its status and
   meaning. The table must hold exactly the codes the code can emit; today
   that is these 17 plus `invalid_json` from `internal/api` (confirm its
   status in step 1):

   | Status | Codes |
   |---|---|
   | 400 | `invalid_json`, `invalid_body` |
   | 401 | `unauthenticated`, `invalid_credentials` |
   | 403 | `forbidden` |
   | 404 | `not_found` |
   | 409 | `email_taken`, `last_admin`, `proposal_not_open`, `reading_in_progress`, `reading_finished`, `voting_closed` |
   | 411 | `length_required` |
   | 413 | `file_too_large` |
   | 422 | `validation_failed` |
   | 500 | `internal` |
   | 502 | `storage_unavailable` |
   | 503 | `not_ready` |

5. **Unknown routes and methods.** What the server answers for a path or
   method it does not have, as `internal/server` does it.
6. **Pagination.** How the paginated lists work (query parameter names,
   default and maximum page size, how the next page is asked for, how the
   last page is recognised), and which lists are not paginated. If the
   paginated lists differ from one another, describe the common part here,
   the rest in each operation, and add the difference to the list.
7. **Order of checks.** The usual order in which a request is checked
   (token, path id, body, admin rule, input rules, state rules), and that an
   operation's description names any exception.
8. **Request id.** Every response carries `X-Request-Id`.

### Groups and operation ids

`tags` appear in this order, each with a one-line description.

| Tag | Operation | `operationId` |
|---|---|---|
| Health | `GET /healthz` | `getHealth` |
| Health | `GET /readyz` | `getReadiness` |
| Accounts | `POST /v1/users` | `signUp` |
| Accounts | `POST /v1/sessions` | `logIn` |
| Accounts | `DELETE /v1/sessions/current` | `logOut` |
| Members | `GET /v1/users` | `listMembers` |
| Members | `GET /v1/users/{id}/profile` | `getProfile` |
| Members | `DELETE /v1/users/{id}` | `removeMember` |
| Members | `PUT /v1/users/{id}/admin` | `grantAdmin` |
| Members | `DELETE /v1/users/{id}/admin` | `revokeAdmin` |
| Books | `POST /v1/books` | `createBook` |
| Books | `GET /v1/books/{id}` | `getBook` |
| Proposals | `POST /v1/books/{id}/proposals` | `createProposal` |
| Proposals | `GET /v1/proposals/{id}` | `getProposal` |
| Proposals | `PUT /v1/proposals/{id}/vote` | `voteForProposal` |
| Proposals | `DELETE /v1/proposals/{id}/vote` | `removeVote` |
| Readings | `POST /v1/readings` | `startReading` |
| Readings | `GET /v1/readings/{id}` | `getReading` |
| Readings | `PUT /v1/readings/{id}/finished` | `finishReading` |
| Library | `GET /v1/library` | `listLibrary` |
| Meetings | `POST /v1/readings/{id}/meetings` | `createMeeting` |
| Meetings | `GET /v1/readings/{id}/meetings` | `listMeetings` |
| Meetings | `GET /v1/meetings/{id}` | `getMeeting` |
| Meetings | `PUT /v1/meetings/{id}` | `updateMeeting` |
| Attendance | `GET /v1/meetings/{id}/attendances` | `listAttendances` |
| Attendance | `PUT /v1/meetings/{id}/attendances/{user_id}` | `confirmAttendance` |
| Attendance | `DELETE /v1/meetings/{id}/attendances/{user_id}` | `unconfirmAttendance` |
| Comments | `POST /v1/books/{id}/comments` | `createComment` |
| Comments | `GET /v1/books/{id}/comments` | `listComments` |
| Comments | `PUT /v1/comments/{id}` | `updateComment` |
| Comments | `DELETE /v1/comments/{id}` | `deleteComment` |
| Ratings | `PUT /v1/books/{id}/rating` | `rateBook` |
| Ratings | `GET /v1/books/{id}/rating` | `getBookRating` |
| Book files | `PUT /v1/books/{id}/files/{format}` | `uploadBookFile` |
| Book files | `GET /v1/books/{id}/files` | `listBookFiles` |
| Book files | `GET /v1/books/{id}/files/{format}/download` | `getBookFileDownloadLink` |

A path sits in the group of its first operation in this table. Only
`/v1/users` holds operations of two groups (`signUp` and `listMembers`); it
sits with Accounts, and each operation still carries its own tag.

### Per-operation checklist

- **Summary:** a short imperative phrase, sentence case, no final period,
  and no two operations share one.
- **Description:** says who may call it ("Any member." or "Admins only." for
  the protected ones), what it does, and anything a client must know that
  the schemas cannot say: idempotency or retry behaviour, exceptions to the
  usual order of checks, side effects such as XP.
- **Security:** `security: [bearerAuth: []]` on every operation except the
  four public ones, which carry an explicit empty `security: []` (the
  OpenAPI way to say "no token needed"; the linter requires it).
- **Parameters:** path parameters use the shared components; every query
  parameter states its type, default, limits, and what an invalid value is
  answered with.
- **Request body:** present exactly when the handler reads one, with
  `required: true` and the right schema.
- **Responses:** exactly the statuses the handler, its service, the auth
  middleware, and the JSON decoder can produce for this operation; no more,
  no fewer. In particular: `401` on every protected operation, `403` on
  every admin-only one, `400` on every one that reads JSON, `422` wherever
  an input rule exists, `404` for each path id, and `500` on every operation
  that can fail unexpectedly. Each error response names its error code and,
  for `not_found`, its message.
- **Success response:** the right status (`200`, `201`, or `204`), the right
  schema, and no body documented for `204`.
- **Shared responses:** an answer that is the same on several operations
  uses one shared response; a shared response's text must be true on every
  operation that references it.

### Schema checklist

- Property names, JSON types, and nesting match the Go struct's `json` tags.
- `required` lists exactly the fields that are always present; a field that
  can be `null` says so with `type: [..., "null"]`; a field that can be
  absent is not required.
- Request schemas state each input rule the service enforces (length limits,
  ranges, allowed values) and, because unknown fields are rejected,
  `additionalProperties: false`.
- Ids are `type: string`; timestamps are `type: string, format: date-time`;
  every enum lists exactly the values the code can produce.
- Every property has a description or a self-evident name, and at least one
  realistic `examples` value on leaf properties.
- List and page schemas name their item schema with `$ref`.

### Behaviour differences

A plain list in the review packet. One line per difference: the operations
involved, what each does, and the smallest change that would make them
agree. It covers only differences a client would notice, such as:

- the same situation answered with different statuses or codes;
- the same kind of field named or typed differently;
- lists that page, order, or name their fields differently;
- the same check done in a different order.

Known before the review starts, to be confirmed and included:

- `uploadBookFile` checks the format and the book id before the admin rule.
- Some admin routes answer invalid JSON before the admin check.

The owner decides what to do with each line after the feature lands.

## Testing

- No Go code changes, so no new Go tests. `go test ./...` must still pass.
- The file's own checks are in step 6: YAML parse, `$ref` and unused
  component check, and an OpenAPI 3.1 lint when an image is available.
- Not covered: nothing runs the reference against the live server, so a
  wrong status in the file can only be caught by reading the code. Say this
  in the packet.

## Notes for the AI

- Do not edit any `.go` file, `sqlc.yaml`, a migration, or generated code.
  If the review finds a real bug in the code, stop and report it.
- Read the handler and its tests before changing an operation; do not
  correct the file from memory of earlier features.
- Keep the file's existing style: two-space indent, flow-style `$ref`
  lines, error codes in backticks, `|` blocks for long descriptions.
- Renaming a component (only `NotFound` is planned) must update every
  reference in the same step.
- `operationId` values are a contract for generated clients from now on;
  use the table exactly.
- Scratch scripts and linter output stay outside the repository.
- The default branch is now `main`.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":15490,"specSha256":"e65ae00d04cbe290dd2e881ccec9fe0b40931fb82e062f04a5a9aa0809fd4c6f","branch":"refs/heads/feature/api-reference-review","head":"6a72a11897e10b4594a891b753be34f8938e9945","baseRef":"refs/heads/main","baseCommit":"6a72a11897e10b4594a891b753be34f8938e9945","sourceTree":"09a9d12cb309a6508224c866f78997200a46abb6","landing":"local-merge","absentOptional":[]} -->

## Try it now

Run or do:

```powershell
docker run --rm -v "${PWD}:/spec" redocly/cli lint /spec/openapi.yaml
```

Expected: `Woohoo! Your API description is valid.` with 4 warnings and no errors.

This proves:

The reference is a valid OpenAPI 3.1 file that a UI developer's tools can load.
