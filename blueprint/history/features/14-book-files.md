# Feature: Book files

**From build-plan:** feature 14
**Build attempt:** 1
**Branch:** feature/book-files
**Status:** verified

## Goal

Admins upload a book's file (epub, pdf, or mobi) through the API, which
stores it in a private Supabase Storage bucket. Any signed-in member can see
which files a book has and get a short-lived signed link to download one.

## In scope

- Supabase settings in `internal/config`, required at startup.
- A new package `internal/supabase`: a small Storage client (upload an
  object, create a signed download URL) on the standard library HTTP client.
- A new package `internal/bookfile` (service, store, handler, sqlc queries),
  wired in `main.go`.
- Three endpoints:
  - `PUT /v1/books/{id}/files/{format}` - admin uploads or replaces the file
  - `GET /v1/books/{id}/files` - any member lists the book's files
  - `GET /v1/books/{id}/files/{format}/download` - any member gets a signed
    download link
- `openapi.yaml`, `.env.example`, `docker-compose.yml`, and the Commands
  section of `AGENTS.md` updated for the new settings and routes.
- Unit tests for config, the Supabase client (against `httptest`), the
  service rules, and the HTTP contract.

## Decisions made by the owner (2026-11-30)

- Uploads go **through the API**; Supabase keys never leave the server.
- The largest accepted file is **50 MB** (52,428,800 bytes).
- Uploading a format the book already has **replaces** it. There is **no
  delete** endpoint.
- A Supabase project with keys is **ready**, so the Supabase settings are
  **required at startup** and the live check does a real upload and download.

## Out of scope

- Deleting a file, or listing every file in the club.
- Checking that the bytes really are an epub, pdf, or mobi. Admins are
  trusted; the format comes from the URL.
- Proxying the download through this server. Members download straight from
  Supabase with the signed link.
- Virus scanning, resumable or chunked uploads, multipart forms, progress
  reporting, download counts, and XP for downloads.
- Creating the Supabase project or bucket. The bucket must already exist and
  be private.
- A migration. The `book_files` table already exists in migration 00001.
- CORS (still an open question in the overview) and the API reference review
  (feature 15).

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] 1. **Settings.** In `internal/config`, add `SupabaseURL`,
  `SupabaseServiceKey`, and `SupabaseBucket` to `Config`, read from
  `SUPABASE_URL`, `SUPABASE_SERVICE_KEY`, and `SUPABASE_BUCKET`. All three
  are required. `SUPABASE_URL` must parse as an absolute `http` or `https`
  URL; store it without a trailing slash. Error messages name the variable
  and never include a value. Extend `config_test.go`. Add the three
  variables to `.env.example` (with a comment that the key is the secret
  service key and must never be committed), pass them through to the `api`
  service in `docker-compose.yml` with the same `${VAR:?...}` guard the
  Postgres variables use, and update the host-run PowerShell line and the
  env notes in the Commands section of `AGENTS.md`.
  **Done when:** `go test ./internal/config/` passes, covering each variable
  missing, a malformed URL, and the trailing-slash trim; and
  `docker compose config` succeeds with the owner's `.env`. If the owner's
  `.env` lacks the three variables, stop and ask for them; do not invent
  values.

- [x] 2. **Supabase Storage client.** Add `internal/supabase` with a
  `Client` built by `New(baseURL, serviceKey, bucket string)`. It owns one
  `http.Client` (never `http.DefaultClient`). Methods:
  - `Upload(ctx, objectPath, contentType string, size int64, body
    io.Reader) error` - `POST {base}/storage/v1/object/{bucket}/{path}` with
    headers `Authorization: Bearer <key>`, `apikey: <key>`, `Content-Type`,
    `x-upsert: true`, and `Content-Length` set from `size`. The body is
    streamed, never buffered whole.
  - `SignedURL(ctx, objectPath string, expiresIn time.Duration,
    downloadName string) (string, error)` - `POST
    {base}/storage/v1/object/sign/{bucket}/{path}` with JSON
    `{"expiresIn": <seconds>}`; the response's `signedURL` is a path that is
    appended to `{base}/storage/v1`, then `&download=<query-escaped name>`
    is added.

  Each path segment is escaped with `url.PathEscape`. A non-2xx answer
  becomes an error that carries the status code and at most the first 200
  bytes of the response body, and never the key. Callers bound each call
  with a context deadline (step 4). Unit tests run the client against an
  `httptest.Server`.
  These request shapes come from the Supabase Storage REST API as the spec
  author knows it; step 7 confirms them against the real service. If the
  real API differs, fix the client and its tests and say so in the report.
  **Done when:** `go test ./internal/supabase/` passes, asserting the
  method, path, headers, and streamed body of an upload, the composed signed
  URL including an escaped download name, and the error for a 400 and a 500
  answer (status present, key absent).

- [x] 3. **Queries and generated code.** Add `internal/bookfile/queries.sql`
  and a matching `sqlc.yaml` block (package `bookfiledb`, out
  `internal/bookfile/bookfiledb`, same options as the other blocks):
  - `GetBookTitle :one` - `select title from books where id = $1`.
  - `UpsertBookFile :one` - insert `(book_id, format, storage_path,
    size_bytes, uploaded_by)`; `on conflict (book_id, format) do update set
    size_bytes = excluded.size_bytes, uploaded_by = excluded.uploaded_by,
    created_at = now()`; return `id, book_id, format, size_bytes,
    uploaded_by, created_at`.
  - `ListBookFiles :many` - the same columns for a book, `order by format`.
  - `GetBookFile :one` - the same columns plus `storage_path` for
    `(book_id, format)`.

  Generate with the sqlc Docker command from `AGENTS.md`.
  **Done when:** `go build ./...` and `go vet ./...` pass with the generated
  `bookfiledb` package present and not hand-edited.

- [x] 4. **Service, store, and service tests.** Add
  `internal/bookfile/bookfile.go` (package comment, `File` type, errors,
  `Store` and `Storage` interfaces, `Service`), `store.go` (`PgStore`), and
  `bookfile_test.go` with hand-written fakes for both interfaces. `Storage`
  is the consumer-side interface with the two `supabase.Client` methods.
  Rules are under Data / contracts. The service wraps the upload in a
  5-minute context deadline and the signing call in a 10-second one.
  **Done when:** `go test ./internal/bookfile/` passes, covering: upload by
  an admin (object path, content type, and size passed to storage; row
  written after the upload); upload by a member refused before storage is
  touched; unknown format; unknown book; sizes 0, 1, exactly 50 MB, and
  50 MB + 1; a storage failure leaving no row; a replace keeping the same
  path; list ordering and the empty list; a download link for an existing
  file with the expected expiry and download name; a download of a format
  the book lacks; and a signing failure.

- [x] 5. **Handler, wiring, and handler tests.** Add
  `internal/bookfile/handler.go` and `handler_test.go`. The upload handler
  reads the raw request body, not JSON. Before reading it, it extends the
  connection's read and write deadlines to 5 minutes with
  `http.NewResponseController` (the server's 15 s read timeout would cut a
  large upload), and wraps the body in `http.MaxBytesReader` at 50 MB.
  Construct the Supabase client and the handler in `main.go` and register
  the routes.
  **Done when:** `go test ./...` passes, with handler tests asserting the
  exact JSON bodies and every status in the table under Data / contracts,
  including a missing `Content-Length`, a declared length over the limit
  answered before the body is read, a 500 that leaks no internal text, a
  storage failure answered with 502, and a 500 when a route is reached
  without an identity.

- [x] 6. **API reference.** Add the three operations to `openapi.yaml` with
  a `FileFormat` path parameter, `BookFile`, `BookFileList`, and
  `DownloadLink` schemas, and the new error responses. The upload's request
  body is `application/octet-stream` (binary). State: who may call each
  route, the 50 MB limit, that `Content-Length` is required, that an upload
  replaces the same format and is safe to retry, that the link expires after
  60 seconds and must not be stored, and that the download itself goes to
  Supabase, not this API.
  **Done when:** every status the handler can return for each route is
  listed in `openapi.yaml`, and the file still parses as YAML.

- [x] 7. **Verify and live check.** Run `gofmt -l .` (no output),
  `go vet ./...`, `go test ./...`, and `go build ./...`. Then, with Docker
  running and the owner's Supabase settings in `.env`, start the stack and
  exercise the routes with one admin and one member: upload a small file as
  the admin, upload refused for the member, list, get a link as the member,
  fetch the link and compare the bytes with what was uploaded, replace the
  file and confirm the new bytes and size, an oversized declared length, an
  unknown format, and an unknown book. Check the stored `book_files` row.
  The live check writes to the owner's real bucket: before uploading,
  confirm the object path it will use does not already exist, and delete the
  test object afterwards with the Storage API. Never print the service key.
  **Done when:** the four commands pass and the live calls return the
  documented statuses, the downloaded bytes match, and the test object is
  gone from the bucket. If Supabase cannot be reached or the settings are
  missing, report the live check as not run; do not claim it.

## Files / areas

- New: `internal/supabase/supabase.go`, `supabase_test.go`.
- New: `internal/bookfile/bookfile.go`, `store.go`, `handler.go`,
  `queries.sql`, `bookfile_test.go`, `handler_test.go`, and generated
  `bookfiledb/`.
- Edit: `internal/config/config.go`, `config_test.go`, `main.go`,
  `sqlc.yaml`, `openapi.yaml`, `.env.example`, `docker-compose.yml`,
  `AGENTS.md` (Commands section only).
- Read for patterns, do not change: `internal/rating/` and
  `internal/comment/` (handler, service, store, test helpers),
  `internal/meeting/` (admin check), `internal/server/` (timeouts, and
  `statusRecorder.Unwrap`, which lets `http.ResponseController` work behind
  the middleware), `internal/api/`.

## Data / contracts

Table `book_files` (existing): `id`, `book_id`, `format` (`epub`, `pdf`,
`mobi`), `storage_path` (unique), `size_bytes` (> 0), `uploaded_by`,
`created_at`, unique `(book_id, format)`. No schema change.

**Settings.** `SUPABASE_URL` (the project URL, for example
`https://abc.supabase.co`), `SUPABASE_SERVICE_KEY` (the secret server-side
key), `SUPABASE_BUCKET` (the private bucket's name). All required; the server
refuses to start without them. The key is never logged, returned, or put in
an error message.

**Caller.** Every route sits behind `requireAuth`. Upload is for admins only
(`account.Identity.IsAdmin`); a member gets 403 `forbidden` "admin access
required" before the body is read or storage is touched. List and download
are for any member. The uploader is always the session's user id.

**Format.** The `{format}` path value must be exactly `epub`, `pdf`, or
`mobi` (lowercase). Anything else is a 404 `not_found` "file format not
found" on both the upload and the download route.

**Object path.** `books/{book_id}.{format}`, for example `books/12.epub`.
It is derived, never taken from the client, so a replace overwrites the same
object and leaves no orphan. `storage_path` stores it and is never returned
by the API.

**Upload.** `PUT /v1/books/{id}/files/{format}` with the raw file bytes as
the request body.

- `Content-Length` is required. Missing (chunked): 411 `length_required`
  "Content-Length is required". Zero: 422 `validation_failed` "the file must
  not be empty". Above 52,428,800: 413 `file_too_large` "the file must be at
  most 50 MB", answered without reading the body.
- The request's own `Content-Type` is ignored. The stored content type comes
  from the format: `application/epub+zip`, `application/pdf`,
  `application/x-mobipocket-ebook`.
- Order: identity, path ids, admin check, length checks, book lookup
  (404 "book not found"), upload to storage, then the database upsert.
- The upsert keeps the row's `id` on a replace and sets `size_bytes`,
  `uploaded_by`, and `created_at` (the upload time) to the new file's.
- The answer is 200 with the file, for a first upload and a replace alike.
  Sending the same file again leaves one object and one row, so a retry is
  safe.
- If storage fails, no row is written or changed. If the database write
  fails after a successful upload, the object is in the bucket with a
  missing or outdated row; the client sees a 500 and a retry repairs it.
  Two admins uploading the same format at once is last-write-wins and may
  briefly leave the row's size describing the other upload; a further upload
  repairs it. Both are accepted limits of this feature.

**File JSON** (upload answer and list items):

```json
{
  "id": "4",
  "book_id": "12",
  "format": "epub",
  "size_bytes": 734003,
  "uploaded_by": "1",
  "created_at": "2026-11-30T18:00:00Z"
}
```

Ids are strings; `size_bytes` is a JSON number; the timestamp is RFC 3339 in
UTC.

**List.** `GET /v1/books/{id}/files` returns `{ "files": [...] }`, ordered by
`format`, at most three items, `[]` when the book has none. Not paginated.
Unknown book: 404.

**Download link.** `GET /v1/books/{id}/files/{format}/download` returns:

```json
{ "url": "https://abc.supabase.co/storage/v1/object/sign/...", "expires_at": "2026-11-30T18:01:00Z" }
```

- The link is valid for 60 seconds from creation. `expires_at` is the
  server's creation time plus 60 seconds (injected clock in the service, for
  tests).
- The link downloads the file under the name `<book title>.<format>`, where
  every character of the title other than letters, digits, space, `-`, and
  `_` is replaced by `_`.
- Anyone holding the link can download until it expires, so it is never
  logged by this server. Each call creates a new link; nothing is stored.
- The book has no file in that format: 404 `not_found` "file not found".
  Unknown book: 404 "book not found".

**Statuses and errors** (shape `{ "error": { "code", "message" } }`):

| Route | Success | Errors |
|---|---|---|
| `PUT /v1/books/{id}/files/{format}` | 200 file | 401; 403 `forbidden`; 404 `not_found` (book, format); 411 `length_required`; 413 `file_too_large`; 422 `validation_failed`; 502 `storage_unavailable`; 500 `internal` |
| `GET /v1/books/{id}/files` | 200 list | 401; 404 `not_found` (book); 500 |
| `GET /v1/books/{id}/files/{format}/download` | 200 link | 401; 404 `not_found` (book, format, file); 502 `storage_unavailable`; 500 |

- A book id that is not a positive integer is a 404 "book not found".
- A body shorter or longer than its declared length is a 400
  `invalid_body` "the request body does not match its Content-Length"; no
  row is written.
- A Supabase failure (unreachable, timeout, or a non-2xx answer) is a 502
  `storage_unavailable` "file storage is unavailable", logged once with the
  request id and the upstream status. Other unexpected errors are a 500
  `internal` "internal server error". No internal text, upstream body, or
  key reaches the client.

## Testing

- `go test ./...` is the gate. Tests follow the existing style:
  table-driven, hand-written fakes, `httptest` for routes and for the
  Supabase client, exact-body assertions, local copies of the `withCaller` /
  `passThrough` auth stand-ins.
- The fake `Storage` records the path, content type, declared size, and the
  bytes it read, and can be told to fail. The fake `Store` counts writes.
- The clock for `expires_at` is injected (`func() time.Time`); no
  `time.Sleep`.
- The handler's deadline extension is exercised only as "does not fail under
  `httptest`"; real slow uploads are not tested.
- The SQL and the real Supabase calls are not covered by unit tests. Step
  7's live check is their only evidence; report it as run or not run.
- The race detector is not available on this machine. No browser tests apply.

Observed before writing this spec, on `master` at the feature 13 merge:
`gofmt -l .` printed nothing, and `go vet ./...`, `go test ./...` (13
packages), and `go build ./...` passed.

## Notes for the AI

- No new dependency: the Supabase client is `net/http` plus
  `encoding/json`. Do not add a Supabase SDK.
- Follow `internal/rating` and `internal/comment` for layout, doc comments,
  error wrapping, and response structs. Never serialize a `bookfiledb` row
  straight to JSON.
- Stream the upload end to end; never read a whole file into memory.
- Authorization lives in the service. The handler does the transport checks
  (length header, deadlines, body cap); the service owns the admin rule, the
  format and size rules, and the order of storage and database writes.
- Keep the 50 MB limit and the 60-second link lifetime as constants, not
  settings.
- Making the Supabase settings required changes how the server starts
  everywhere, including in production; say so in the final report so the
  owner sets the three variables on Render before deploying.
- Never hand-edit `bookfiledb/`. Regenerate it and include the output.
- No AI attribution in commits or pull requests.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":17698,"specSha256":"16ae42306ac62d4b5303f2fb97d7de537e09c4c7637da2ac08be27e39502f25f","branch":"refs/heads/feature/book-files","head":"8d73c59348c22aa5002ffd061d23262bd3d60195","baseRef":"refs/heads/master","baseCommit":"76c6bb5f8e8712289e003a40b9cccbde076602d0","sourceTree":"9d3dd8164228c7e4fe41750aa01e65a103d8058b","landing":"local-merge","absentOptional":[]} -->

## Independent review

**Status:** passed
**Target commit:** 8d73c59348c22aa5002ffd061d23262bd3d60195
**Base commit:** 76c6bb5f8e8712289e003a40b9cccbde076602d0
**Base ref:** master
**Spec hash:** 16ae42306ac62d4b5303f2fb97d7de537e09c4c7637da2ac08be27e39502f25f
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-11-30T16:25:19Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-11-30T16:29:38Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Handoff

Review the active spec and the complete `76c6bb5f8e8712289e003a40b9cccbde076602d0..8d73c59348c22aa5002ffd061d23262bd3d60195` delta in a fresh
session or isolated subagent without the builder conversation. Run all Audit lenses from scratch.
Run Check when required above. Do not edit product code, accept findings, or
reuse the existing findings as the review scope.

### Commands

- `git rev-parse HEAD`, `git merge-base master HEAD`, `sha256sum blueprint/context/current-feature.md`, `git status --porcelain --untracked-files=all`: pass (HEAD equals the target, the merge base equals the base commit, the spec hash matches, and only `blueprint/context/review.md` differed before the review)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test ./...`: pass (exit 0; 15 packages with tests)
- `go test -count=1 -cover ./internal/bookfile/ ./internal/supabase/ ./internal/config/`: pass (83.2%, 91.7%, 100.0%)
- `go test -race ./...`: unavailable (`CGO_ENABLED=0`, no C compiler on this machine)
- `docker compose config` and `docker compose up --build`: unavailable (the reviewer was not allowed to start Docker)
- Live Supabase Storage upload, signed link, and download: unavailable (no network calls allowed)

### Evidence

- Reviewed the whole `76c6bb5..8d73c59` delta, 21 files: `internal/bookfile/` (service, handler, store, `queries.sql`, generated `bookfiledb/`, both test files), `internal/supabase/` (client and tests), `internal/config/` (code and tests), `main.go`, `sqlc.yaml`, `openapi.yaml`, `.env.example`, `docker-compose.yml`, `AGENTS.md`, and the spec. `.env` was not read.
- Security: the three routes sit behind `requireAuth`; the admin rule is in the service (bookfile.go:132) and runs before the body is read; the object path is derived from the book id and format (bookfile.go:207), never from the client; the service key is sent only in request headers (supabase.go:110-111) and appears in no error text, log line, or response; the signed link is returned but never logged; upstream error text stops at the log (handler.go:158) and the client gets a fixed 502 message.
- Performance: the upload is streamed end to end with a declared length and three size guards (service check, `io.LimitReader`, `http.MaxBytesReader`); both Supabase calls carry a context deadline (5 minutes, 10 seconds); no database connection is held during the upload; the list returns at most three rows.
- Quality: handler, service, and store follow the layering and response-struct rules in `coding-standards.md`; no new dependency (`go.mod` and `go.sum` unchanged); generated SQL matches `queries.sql`; all ten `/v1/books` route patterns were read and none conflict.
- Tests: service and handler tests assert exact bodies and every status in the spec's table, including 411, 413 before the body is read, 400 on a length mismatch, 502 without upstream text, and 500 without an identity; the Supabase client tests assert method, path, headers, streamed body, the composed link, and key-free errors. No skipped tests and no `time.Sleep`.
- Ledger: F-39, F-40, F-41, F-42, and F-32 re-examined and annotated; F-43 added. No P0 or P1 finding is `open` or `fixed`.

### Findings

- F-43 [P3] unverified (new): the upload's body counter can be read while the HTTP client is still reading the body
- F-39 [P3] open (re-examined): book file store database calls run without a deadline
- F-40 [P3] open (re-examined): book file SQL and the real Supabase calls have only a one-off manual run as evidence
- F-41 [P3] open (re-examined): upload checks the format before the admin rule
- F-42 [P3] unverified (re-examined): the 5-minute deadline extension has never been exercised
- F-32 [P3] open (re-examined): no test registers all handlers on one mux

### Remaining risk

- `go test -race ./...` could not run (no cgo on this machine), so F-43 and any other data race are unchecked.
- No database was started: `internal/bookfile/store.go` and the four SQL statements were verified by reading only (F-40).
- No call to Supabase was made: the upload and signing request shapes, the 60-second expiry, and the download name rest on the builder's single live run recorded in F-40.
- `docker compose config` was not run, so the three new `${VAR:?...}` guards in `docker-compose.yml` were checked by reading only.
- The binary was not started, so the combined route registration in `main.go` was not executed (F-32), and no upload was sent through the real middleware or past the server's 15-second read timeout (F-42).
- Not exercised by anyone: the 502 path against the real service, a file near 50 MB, `mobi` and `epub` uploads, and any size or time limit a production proxy may impose.
- Deployment: the three Supabase settings are now required at startup, so the production host needs them set before this commit is deployed.
- The Blueprint run-state helper was not invoked, because the reviewer may write only the findings ledger and this file.

## Try it now

Run or do:

Rebuild your stack so the API includes the new routes (you run this): `docker compose up --build -d`. Then, in PowerShell, with an admin's session token from `POST /v1/sessions`, the id of an existing book in place of `1`, and any small PDF on disk:

```powershell
curl.exe -s -X PUT -H "Authorization: Bearer <admin token>" --data-binary "@C:\path\to\small.pdf" "http://localhost:8080/v1/books/1/files/pdf"
curl.exe -s -H "Authorization: Bearer <admin token>" "http://localhost:8080/v1/books/1/files/pdf/download"
```

Open the `url` from the second answer in a browser within 60 seconds.

Expected: the first call returns status 200 and a file such as

```json
{"id":"1","book_id":"1","format":"pdf","size_bytes":31,"uploaded_by":"1","created_at":"2026-11-30T16:00:31Z"}
```

The second returns a `url` and an `expires_at` one minute ahead, and the browser downloads the PDF named after the book's title.

This proves:

An admin can upload a book's file through the API, and a signed-in member gets a short-lived link that downloads it straight from Supabase.

Note: this writes `books/1.pdf` to your real bucket and leaves it there; there is no delete endpoint.
