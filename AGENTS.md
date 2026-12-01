# AGENTS.md

Instructions for AI coding agents working in this project. This is the cross-tool
entry point. Codex, Google Antigravity, and OpenCode read `AGENTS.md`. Other
compatible tools do too. Claude Code reads `CLAUDE.md`, which imports this file,
so there is a single source of truth.

Claude Code, Codex, and every other AI tool must not add AI attribution to
commits or pull requests, including AI `Co-Authored-By` trailers or generated-by
signatures. Preserve genuine human attribution. See
[Commit and PR attribution](blueprint/context/ai-interaction.md#commit-and-pr-attribution)
for optional tool settings.

## What this is

`mate-literario-server` is the Go backend server for Mate Literario.

> TODO: replace this line with the problem the project solves once
> `blueprint/project-plan.md` is filled in, then run `/overview`.

The app is already scaffolded (Go module, `main.go`). This project is built with
the **AI Blueprint**, a workflow layer on top of that app, not an app skeleton.
Never run a framework scaffolder inside this directory; it already holds the
blueprint files (`AGENTS.md`, `CLAUDE.md`, `.agents/`, `.claude/`, `blueprint/`).

The workflow is defined by the local skills and context files below.

## Proportional engineering

Build for established requirements, not hypothetical scale, threats, or future
flexibility. Reuse existing code, the standard library, native platform features,
and installed dependencies before adding machinery.

- Unknown scale or extensibility defaults to the smaller reversible design. Do
  not infer enterprise, multi-tenant, hostile-user, or compliance requirements.
- Derive trust and data-integrity boundaries from actual reachability: untrusted
  input, auth/session/ownership, shared persisted data, destructive operations,
  payments, secrets, and sensitive data.
- Ask only when an unknown materially changes behavior, architecture, persisted
  data, interoperability, a real security boundary, or cost. Otherwise choose the
  simplest repository-native implementation.
- Add an abstraction, dependency, service, configuration surface, compatibility
  layer, or security mechanism only for a current requirement.
- Simplicity never removes real trust-boundary validation, data-loss prevention,
  accessibility, explicit security requirements, configured tests, or project rules.
- Stack-specific template standards apply only when the project uses that stack.

## Read these when relevant

- `blueprint/config.json` - deterministic project workflow settings
- `blueprint/workflow.md` - workflow reference for configuration, skills, dashboard activity, and checks
- `blueprint/context/project-overview.md` - the project's source of truth
- `blueprint/context/coding-standards.md` - read before changing code
- `blueprint/context/ai-interaction.md` - read when running the Blueprint workflow
- `blueprint/context/current-feature.md` - the one feature or fix being built in this checkout

Reuse relevant context already loaded in the session. Claude Code imports only
this file; its Blueprint skills load the other files on demand.

## Workflow

Build one feature or fix at a time, behind review gates. The feature
loop is `/feature` -> `/implement` -> `/check` -> `/audit current` ->
`/complete`; approve the Feature spec before Implement. Each command is a local
skill at `.agents/skills/<skill>/SKILL.md` or `.claude/skills/<skill>/SKILL.md`
that carries its own instructions. Claude Code and Google Antigravity use slash
commands such as `/feature`, Codex uses `$feature`, and other tools can follow
the matching `SKILL.md` when asked.

Skills: `adopt`, `audit`, `blueprint-doctor`, `blueprint-status`, `brief`,
`check`, `ci`, `complete`, `debug`, `discovery`, `explore`, `feature`, `fix`,
`implement`, `onboard`, `overview`, `prototype`, and `tests`, plus the
explicit-only `autopilot` and `continuous`.

- Keep one active work item per checkout. Parallel work needs its own clone or
  Git worktree and branch; never replace another worker's active spec.
- `blueprint/config.json` can make review or verification stricter and tune
  local workflow settings. It never grants permission to commit, merge, push,
  deploy, publish, send, delete data, waive a failing check, or accept a finding.
- Never create or edit `blueprint/.state/run.json` directly. Tracked skills
  record dashboard activity through the managed helper.

## Commands

Go 1.26 project, standard Go toolchain. No package manager beyond Go modules;
there is no `package.json`.

- Run locally: `go run .`
- Build: `go build ./...`
- Build binary: `go build -o bin/mate-literario-server .`
- Run built binary: `./bin/mate-literario-server`
- Vet: `go vet ./...`
- Format: `gofmt -l -w .` (check only: `gofmt -l .`)
- Dependencies: `go mod tidy`

Local environment (Docker Desktop must be running). First copy `.env.example`
to `.env`; Docker Compose reads it automatically.

- Full stack (Postgres + API): `docker compose up --build`; stop with
  `docker compose down` (add `-v` to wipe the database volume)
- Database only: `docker compose up -d db`
- Run the API on the host against that database. The app reads env vars, not
  `.env`, so set them in the shell first. PowerShell (use the Supabase values
  from your `.env`):
  `$env:DATABASE_URL = "postgres://mate:mate@localhost:5432/mate_literario?sslmode=disable"; $env:SUPABASE_URL = "https://your-project.supabase.co"; $env:SUPABASE_SERVICE_KEY = "<service key>"; $env:SUPABASE_BUCKET = "<bucket>"; go run .`
- Required settings: `DATABASE_URL`, `SUPABASE_URL`, `SUPABASE_SERVICE_KEY`,
  and `SUPABASE_BUCKET` (`PORT` is optional). The server refuses to start
  when one is missing, in production too. Book files live in a private
  Supabase Storage bucket; `SUPABASE_SERVICE_KEY` is the secret server-side
  key and must never be committed, logged, or sent to a client.
- Optional setting: `CORS_ALLOWED_ORIGINS`, the comma-separated addresses of
  the browser UI allowed to call the API, written exactly as a browser sends
  them (for example `http://localhost:5173,https://club.example.com`). Empty
  means none. The server refuses to start on a malformed entry. With
  `go run .`, set it in the shell like the others.
- psql into the database: `docker compose exec db psql -U mate -d mate_literario`

First admin: sign-up never makes an admin, and only admins can grant admin.
After the owner signs up, run this once (locally in the psql above; in
production in the database host's SQL console), then grant other admins
through the API:

```sql
update users set is_admin = true
where lower(email) = lower('owner@example.com') and deleted_at is null;
```

Migrations are embedded in the binary (`internal/database/migrations/`) and run
automatically at startup, before the server listens. Add a schema change as a
new numbered goose file; never edit an applied migration.

Queries are written in SQL and compiled to Go with sqlc (config: `sqlc.yaml`;
schema read from the migrations). After changing a `queries.sql` file or adding
a migration, regenerate and commit the output; never hand-edit generated code:

- PowerShell: `docker run --rm -v "${PWD}:/src" -w /src sqlc/sqlc:1.29.0 generate`
- Git Bash: `MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src" -w /src sqlc/sqlc:1.29.0 generate`

API reference: `openapi.yaml` (OpenAPI 3.1). Update it in the same change as
any handler.

Dev server: port `8080` (override with `PORT`). Health checks:
`GET /healthz` (process up) and `GET /readyz` (database reachable).

- Test: `go test ./...` (Go's built-in runner; tests live next to the code as
  `x_test.go`). Run one package with `go test ./internal/config/`, one test with
  `go test ./internal/config/ -run TestLoad -v`.

Tests are the gate for logic-bearing changes: `/feature` and `/implement` add
focused unit tests and run `go test ./...` before a step is done. The race
detector (`go test -race ./...`) needs cgo and a C compiler, which this
Windows machine does not have (`CGO_ENABLED=0`), so it is not part of the local
command; a Linux CI runner can add it later.

No browser UI exists in this repo, so browser testing does not apply yet. If a
UI is added later, run `/tests browser` or `$tests browser` to add a harness and
document its exact command as `Browser tests`.
