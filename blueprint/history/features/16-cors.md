# Feature: CORS

**From build-plan:** feature 16
**Build attempt:** 1
**Branch:** feature/cors
**Status:** verified

## Goal

A browser UI served from another address can call this API. The server names
the addresses (origins) it allows in one setting, answers the browser's
preflight requests for them, and gives no CORS permission to any other
address. With the setting empty, the server behaves exactly as it does today.

## In scope

- A new optional setting, `CORS_ALLOWED_ORIGINS`: a comma-separated list of
  exact origins, validated at startup.
- One middleware in `internal/server` that, for an allowed origin, adds the
  CORS response headers to every response (success and error alike) and
  answers preflight requests.
- Wiring: `config.Load` -> `main.go` -> `server.New`.
- Documentation: `openapi.yaml` (a new section in `info.description`),
  `AGENTS.md` (settings), `.env.example`, and `docker-compose.yml` (pass the
  setting through to the API container).
- Tests for the setting's validation and for the middleware.

## Out of scope

- The UI itself, and choosing its addresses. The addresses are configuration
  values the owner sets locally and in Render; none is written in code.
- Cookies or `Access-Control-Allow-Credentials`. The API authenticates with a
  bearer token in the `Authorization` header, so credentials mode is not
  needed.
- A wildcard (`*`) or pattern-matched origins. Only exact origins.
- Refusing requests from other origins on the server. CORS tells the browser
  what a page may read; a request from an address that is not allowed is
  still handled as today, only without CORS headers, so the browser blocks
  the page from reading the answer. Tools such as curl are unaffected.
- CORS rules of the Supabase bucket. Download links point at Supabase, not at
  this API.
- `OPTIONS` operations in `openapi.yaml`. Preflight is described in prose.
- Features 17 to 19.

## Build loop

`workflow.stepReview` is `feature` and `workflow.checkpointCommits` is
`disabled`: build the steps in order, run each step's check before moving on,
make no commits, and stop for one review when every step is done. `/complete`
creates the final feature commit.

## Build steps

- [x] **1. Setting.** Add `CORSAllowedOrigins []string` to `config.Config` and
  read `CORS_ALLOWED_ORIGINS` in `config.Load`, following the rules under
  Data / contracts. Extend the table in `internal/config/config_test.go`.
  **Done when:** `go test ./internal/config/` passes with cases for: unset,
  empty, one origin, two origins with spaces around the comma, and each
  rejected form listed under Data / contracts, including
  `https://club.example.com:443`, `http://localhost:80`,
  `http://localhost:5173?`, and `http://localhost:5173#`; every rejection's
  error names `CORS_ALLOWED_ORIGINS`.

- [x] **2. Middleware.** Add `internal/server/cors.go` with an unexported
  `cors(allowed []string, next http.Handler) http.Handler` that implements
  the behaviour under Data / contracts. Add `internal/server/cors_test.go`
  using `net/http/httptest`. Before writing the header lists, search the
  handlers for response headers a browser page would need to read (for
  example `Location`); add any that exist to `Access-Control-Expose-Headers`
  and to this spec's contract, and report it.
  **Done when:** `go test ./internal/server/` passes with a case for every
  row of the behaviour table under Data / contracts.

- [x] **3. Wiring.** Add an `allowedOrigins []string` parameter to
  `server.New`, place the middleware in the chain as
  `recoverPanic(requestID(logRequests(cors(mux))))`, and pass
  `cfg.CORSAllowedOrigins` from `main.go`. Log the allowed origins once at
  startup (one info line, `cors allowed origins`, with the list). Add a test
  that goes through `server.New`'s handler.
  **Done when:** through the full handler, with one origin configured, a
  preflight from that origin gets `204` with the CORS headers and an
  `X-Request-Id`; `GET /healthz` from that origin gets `200` with
  `Access-Control-Allow-Origin`; an unknown path from that origin gets the
  usual `404` JSON error with `Access-Control-Allow-Origin`; and with no
  origins configured, `GET /healthz` with an `Origin` header has no
  `Access-Control-*` header and no `Vary` header. `go build ./...` passes.

- [x] **4. Documentation.** Add a `## Browsers (CORS)` section to
  `info.description` in `openapi.yaml`, after `## Request id`, stating: the
  setting, that only listed origins get CORS headers, the allowed methods and
  request headers, that `X-Request-Id` is readable by the page, that
  credentials mode is not used, and that a preflight from an allowed origin
  answers `204` on any path. Add `CORS_ALLOWED_ORIGINS` to `.env.example`
  (commented explanation, local example value), to `docker-compose.yml`'s
  `api.environment` as `${CORS_ALLOWED_ORIGINS:-}`, and to the settings
  paragraph and the PowerShell example note in `AGENTS.md` as optional.
  **Done when:** `docker run --rm -v "${PWD}:/spec" redocly/cli lint
  /spec/openapi.yaml` still reports the file valid with the same 4 warnings,
  and `docker compose config` succeeds with the variable unset.

- [x] **5. Final gate.** Run `gofmt -l .` (no output), `go vet ./...`,
  `go build ./...`, and `go test ./...`.
  **Done when:** all four pass.

## Files / areas

- `internal/config/config.go`, `internal/config/config_test.go`
- `internal/server/cors.go` (new), `internal/server/cors_test.go` (new)
- `internal/server/server.go` (signature of `New`, middleware chain)
- `main.go` (pass the setting; startup log line)
- `openapi.yaml`, `AGENTS.md`, `.env.example`, `docker-compose.yml`

No migration, no query, no generated code, no new dependency.

## Data / contracts

### Setting `CORS_ALLOWED_ORIGINS`

- Optional. Unset or empty means no origin is allowed and the middleware is
  not installed: responses are identical to today's.
- Otherwise a comma-separated list. Spaces around each entry are trimmed.
- Each entry must be an exact origin in the form a browser sends it:
  `http://` or `https://`, then a host, then an optional `:port`. All
  lower-case. Examples: `http://localhost:5173`, `https://club.example.com`.
- The server refuses to start, with an error that names
  `CORS_ALLOWED_ORIGINS` and quotes the entry at fault (origins are not
  secrets), when an entry:
  - is empty (for example a trailing comma);
  - is `*` or contains `*`;
  - has no scheme, or a scheme other than `http` or `https`;
  - has no host;
  - has a path (including a lone trailing `/`), a query, a fragment, or user
    information;
  - contains an upper-case letter;
  - names the scheme's default port (`:80` on `http`, `:443` on `https`),
    because a browser never sends it and the entry could not match;
  - is not exactly `scheme://host[:port]` when rebuilt from its parsed parts.
    This covers a bare trailing `?` or `#`, which `url.Parse` reports as an
    empty query or fragment.
- A repeated entry is accepted.
- Matching is an exact, case-sensitive string comparison between the request's
  `Origin` header and the entries.

### Behaviour of the middleware (one or more origins configured)

Constants:

- Allowed methods: `GET, POST, PUT, DELETE` (every method the API uses).
- Allowed request headers: `Authorization, Content-Type` (the only request
  headers the API reads that a browser does not send on its own).
- Exposed response header: `X-Request-Id`.
- Preflight cache: `Access-Control-Max-Age: 600`.

A preflight is a request with method `OPTIONS`, an `Origin` header, and a
non-empty `Access-Control-Request-Method` header.

| Request | Response |
|---|---|
| Any request | `Vary: Origin` is added |
| No `Origin` header | Passed on unchanged; no `Access-Control-*` header |
| `Origin` not in the list (any method, preflight included) | Passed on unchanged; no `Access-Control-*` header. A preflight therefore gets today's `404` `not_found` |
| `Origin` in the list, not a preflight | Passed on; the response, whatever its status, carries `Access-Control-Allow-Origin: <that origin>` and `Access-Control-Expose-Headers: X-Request-Id` |
| `Origin` in the list, preflight, any path | `204`, empty body, with `Access-Control-Allow-Origin: <that origin>`, `Access-Control-Allow-Methods`, `Access-Control-Allow-Headers`, `Access-Control-Max-Age`; not passed on to the routes |
| `Origin` in the list, `OPTIONS` without `Access-Control-Request-Method` | Not a preflight: passed on (today's `404`), with `Access-Control-Allow-Origin` |

- `Access-Control-Allow-Origin` is always the single matching origin, never
  `*` and never a list.
- `Access-Control-Allow-Credentials` is never sent.
- The preflight answer does not depend on the path, the requested method, or
  the requested headers; it always returns the constants above.
- Because the middleware sits inside `requestID` and `logRequests`, a
  preflight carries `X-Request-Id` and is logged like any request (its
  `route` is empty). A `500` written by `recoverPanic` keeps the CORS headers
  already set, so the page can read it.
- Existing status codes, bodies, and the "404, never 405" rule do not change.

## Testing

- `internal/config/config_test.go`: table cases named in step 1.
- `internal/server/cors_test.go`: one case per row of the behaviour table,
  plus the full-handler cases in step 3, using `httptest.NewRecorder` and a
  stub next handler. No database is needed; `server.New` is called with a nil
  `Pinger` and only `/healthz` and an unknown path are requested.
- No test uses a real browser. The try-it path is a `curl` preflight against a
  running server; `/implement` writes it.
- Final gate: `gofmt -l .`, `go vet ./...`, `go build ./...`, `go test ./...`.
  Observed before this spec: all four pass on `main`.

## Notes for the AI

- Standard library only. Do not add a CORS package.
- Do not change any handler, any status code, or any existing response body.
- The setting is optional on purpose: the UI's addresses are not known yet,
  and a required setting would stop the current Render deploy from starting.
- Write the header with `w.Header().Add("Vary", "Origin")`, not
  `Set`, so a `Vary` value written elsewhere is kept.
- Keep `.env` unread; only `.env.example` is edited.
- `internal/server` has no tests today; the new file is the package's first.
- Update `openapi.yaml` in the same change, as `AGENTS.md` requires.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":10402,"specSha256":"84b39ad5fba88e5f9d508828fd5cad795dd931a20a78b0c9111eec2be83da2fa","branch":"refs/heads/feature/cors","head":"e4d4acf71314d04d794d6ccef194f5193bfd136a","baseRef":"refs/heads/main","baseCommit":"442a3dd7218fc478604f61ca9534e3dcdf452486","sourceTree":"2bf23fa4fdfb61f5b7c14083c0d14ed8cad6f9c4","landing":"local-merge","absentOptional":[]} -->

## Findings

### 16/F-44 [P3] closed - The CORS spec accepts origin entries that no browser can ever match

**File:** blueprint/context/current-feature.md:120
**Found:** 2026-12-01 by /audit (scope: current; lens: all; spec only, no code written yet)
**Why it matters:** The spec matches the request's `Origin` header by exact
string comparison, and its list of rejected entries (lines 123-131) leaves
two kinds of entry that pass validation and then silently never match. First,
an explicit default port: a browser sends `https://club.example.com`, never
`https://club.example.com:443` (same for `:80` on `http`), so that entry
allows nothing. Second, a bare `?` or `#` (`http://localhost:5173?`):
`url.Parse` reports an empty query and an empty fragment for it, so a
field-by-field check accepts it, and step 1's test list (line 59) names no
such case. In both cases the server starts, logs the entry as allowed, and
the UI is blocked with no server-side hint.
**Suggested fix:** Before `/implement`, add to the spec's rejected list: an
explicit `:80` on `http` or `:443` on `https`, and any entry that is not
exactly `scheme://host[:port]` when rebuilt from its parsed parts (which
covers the bare `?` and `#`). Add one test case for each to step 1.
**Resolution:** 2026-12-01: spec revised before implementation. The rejected list now includes a default port (`:80` on `http`, `:443` on `https`) and any entry that is not exactly `scheme://host[:port]` when rebuilt from its parsed parts; step 1 names a test case for each. Awaiting re-review by /audit against the implemented code.
Closed 2026-12-01 by /audit independent (scope: current, Feature 16, target
e4d4acf). Re-examined the revised spec (current-feature.md:135-139) and the
code that implements it: `originProblem` rejects any entry that is not exactly
`scheme://host[:port]` when rebuilt (internal/config/config.go:115) and a
default port (:118). `TestLoad` has a passing case for each form the finding
named: `https://club.example.com:443`, `http://localhost:80`,
`http://localhost:5173?` and `http://localhost:5173#`
(internal/config/config_test.go:84-87). The repair introduced no new defect.
A narrower remainder of the same class (other entries that pass and cannot
match) is recorded separately as F-45.

## Independent review

**Status:** passed
**Target commit:** e4d4acf71314d04d794d6ccef194f5193bfd136a
**Base commit:** 442a3dd7218fc478604f61ca9534e3dcdf452486
**Base ref:** main
**Spec hash:** 84b39ad5fba88e5f9d508828fd5cad795dd931a20a78b0c9111eec2be83da2fa
**Prepared by:** claude
**Builder model:** claude-fable-5-2
**Requested reviewer:** claude
**Requested model:** claude-fable-5-2
**Requested execution:** automatic
**Requested at:** 2026-12-01T14:23:05Z
**Workflow:** regular
**Check required:** no
**Reviewer adapter:** claude
**Reviewer model:** claude-fable-5-2
**Reviewer context:** fresh subagent
**Actual execution:** automatic
**Reviewed at:** 2026-12-01T14:25:24Z
**Scope:** current
**Lenses:** quality, security, performance, tests
**Verdict:** passed
**Check result:** not-required

### Commands

- `git rev-parse HEAD`, `git merge-base main HEAD`, `git status --porcelain -uall`, `sha256sum blueprint/context/current-feature.md`: pass (HEAD equals the target, the merge base with `main` equals the base, the spec hash matches, and only `blueprint/context/review.md` differed from the target before this review)
- `gofmt -l .`: pass (no output)
- `go vet ./...`: pass
- `go build ./...`: pass
- `go test -count=1 ./...`: pass (every package with tests reports ok)
- `go test -count=1 -cover ./internal/server/ ./internal/config/`: pass (61.6% and 100.0%)
- `docker run --rm -v <repo>:/spec redocly/cli lint /spec/openapi.yaml`: pass (valid, 4 warnings, as the spec expects)
- `docker compose config` with the variable unset (spec step 4): unavailable (outside the reviewer's permitted commands; Compose would read `.env`)
- `go test -race ./...`: unavailable (needs cgo; `CGO_ENABLED=0` on this machine)
- `curl` preflight against a running server: unavailable (the reviewer does not start the server)

### Evidence

- Reviewed the complete `442a3dd..e4d4acf` delta: `internal/config/config.go`, `internal/config/config_test.go`, `internal/server/cors.go`, `internal/server/cors_test.go`, `internal/server/server.go`, `main.go`, `openapi.yaml`, `AGENTS.md`, `.env.example`, `docker-compose.yml`, and the spec; plus `internal/server/middleware.go` and every header read or written in non-test Go code. `.env` was not read.
- Security: `Access-Control-Allow-Origin` is set only to a request `Origin` found by exact string match in the configured list (cors.go:33-37), never `*`, never a list; `Access-Control-Allow-Credentials` is never set; the echoed value always comes from validated configuration. Authentication is unchanged (bearer token), so an unlisted origin gains nothing. Tests pin the null origin, a case-different origin, and a prefix-extended origin as not allowed.
- Contract: every row of the spec's behaviour table has a case in `TestCORS`; the step 3 full-handler cases are in `TestServerCORS` and `TestServerWithoutCORS`; every rejected entry form in the spec has a row in `TestLoad`, each asserting the error names `CORS_ALLOWED_ORIGINS`.
- Header lists: the only request header the API reads is `Authorization` (internal/account/handler.go:42), plus `Content-Type` on bodies; the only response headers set are `Content-Type`, `X-Request-Id`, and `WWW-Authenticate: Bearer`, so exposing `X-Request-Id` alone matches the spec. No handler sets `Location`.
- With no origins configured, `cors` returns the next handler itself (cors.go:24-26), so responses are unchanged; `TestServerWithoutCORS` asserts no `Vary` and no `Access-Control-*` header.
- Performance: one `slices.Contains` over the configured list per request; no I/O, no allocation beyond headers.
- No skipped, focused, or placeholder tests in the delta.

### Findings

- F-45 [P3] open (new): a few origin forms (leading-zero or out-of-range port, non-ASCII host, long-form IPv6) pass validation but can never match a browser.
- F-44 [P3] closed: the spec and code now reject a default port and any entry that does not rebuild to `scheme://host[:port]`, with tests.
- F-07 [P3] open (updated, narrower): `internal/server` now has tests through `New`; `/readyz`, `recoverPanic` (including the "500 keeps CORS headers" contract line), and request-id replacement remain untested.

### Remaining risk

- `docker compose config` with `CORS_ALLOWED_ORIGINS` unset was not run by the reviewer; `${CORS_ALLOWED_ORIGINS:-}` is valid by reading.
- `go test -race ./...` is unavailable on this machine; the middleware holds no shared mutable state (the origin list is read-only after startup).
- No real browser and no running server were used: the preflight and the CORS headers are verified through `httptest` only. The first real UI call (or the spec's `curl` preflight) is the first end-to-end evidence.
- The "500 from `recoverPanic` keeps the CORS headers" behaviour is verified by reading only (see F-07).
- F-45 was found by reading `net/url` behaviour; the reviewer could not add a test to execute it.
- A UI that later sends a request header other than `Authorization` or `Content-Type`, or uses a method other than `GET`, `POST`, `PUT`, `DELETE`, will fail its preflight until the constants in `internal/server/cors.go` are extended.
- The run-state dashboard helper was not invoked, because the reviewer was limited to writing the findings ledger and this receipt.

## Try it now

Run or do:

Start the stack with one allowed address, then send a browser-style preflight (PowerShell, Docker Desktop running):

```powershell
$env:CORS_ALLOWED_ORIGINS = "http://localhost:5173"; docker compose up --build -d
curl.exe -i -X OPTIONS http://localhost:8080/v1/books -H "Origin: http://localhost:5173" -H "Access-Control-Request-Method: GET"
```

Expected:

`HTTP/1.1 204 No Content`, with these headers among the others:

```text
Access-Control-Allow-Origin: http://localhost:5173
Access-Control-Allow-Methods: GET, POST, PUT, DELETE
Access-Control-Allow-Headers: Authorization, Content-Type
Access-Control-Max-Age: 600
Vary: Origin
```

Repeat the `curl.exe` line with `Origin: https://evil.example.com`: it answers `404` with no `Access-Control-` header.

This proves:

The running server grants CORS permission to the address in `CORS_ALLOWED_ORIGINS` and to no other address.
