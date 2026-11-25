# Mate Literario Server - Project Overview

<!-- blueprint:source-hash 946cb8dc06a678b0a00cd9e0679d889642de84673a4214b07fb53ce284b4984c -->

> Go JSON API and PostgreSQL database for one friends' book club: books,
> proposals, votes, meetings, attendance, XP, and book file downloads.

## Problem

Today the club's activity has no single home: what was read, what's next, who
came, and where the book file lives. This backend records books, proposals,
votes, meetings, and attendance, and serves the book files. XP and levels reward
showing up and proposing books.

Secondary goal: a practice ground for SOLID, design patterns, SQL, and
concurrency in Go. Scope is API and database only; there is no UI here.
Endpoints must be simple enough that a UI can be built later without asking how
they work.

## Users

| User | Needs |
|---|---|
| Member | View the library, propose, vote, comment, rate, download files, see their profile |
| Admin | A member with `is_admin`. Also picks the next book, finishes a book, adds books directly, uploads files, manages meetings and attendance, removes members, grants or revokes admin |
| Future UI developer | The direct consumer of the API; needs consistent endpoints and an OpenAPI reference |

- Access tiers: anonymous (sign up, log in only), member, admin.
- One club. Sign-up is open; admins remove unwanted members.
- Not for other clubs or the general public.

## Features

Build order from `blueprint/build-plan.md`. Headline loop: **propose -> vote ->
admin picks -> meetings -> attendance -> XP**.

1. **Accounts** - sign up, log in, log out; bcrypt passwords; token checked on every request.
2. **Roles and user management** - grant or revoke admin, remove (soft-delete) members; the last admin is protected.
3. **Book catalog** - add books and view a book's details.
4. **Proposals** - recommend a book with a pitch; one live proposal per book.
5. **XP ledger** - automatic points for a proposal, with no double awards.
6. **Voting** - vote or unvote on proposals in `reading_proposal`, with vote counts.
7. **Club readings** - admins pick a proposal to read now, mark it as read, or add a book directly.
8. **Library** - list books by status: proposed, currently reading, already read.
9. **Meetings** - admins create and edit meetings for the current book.
10. **Attendance** - admins confirm or un-confirm attendance; XP awarded and reversed.
11. **Profile** - a member's meetings attended, total XP, and level.
12. **Comments** - add, edit, and delete your own comments on a book.
13. **Ratings** - score a book from 1 to 10; the book shows its average.
14. **Book files** - admins upload a file (epub, pdf, mobi); members download through a short-lived signed link.
15. **API reference review** - a final consistency pass over every endpoint and the OpenAPI file.

Not in the MVP: UI, reminders, more XP rules, native mobile.

## Data model

Source of truth: `blueprint/reference/schema.sql` (draft v3, PostgreSQL 14+),
explained in `blueprint/reference/schema.md`. The plan makes `schema.sql` the
first goose migration. If this summary and the SQL disagree, the SQL wins.

Conventions: `bigint` identity PKs; `timestamptz` set by the DB on insert;
`updated_at` and `edited_at` set by the app; foreign keys never cascade (rows
are kept or soft-deleted).

### users

- `id`, `email` (unique on `lower(email)`, soft-deleted users included), `password_hash`
- `display_name` (1-60 chars trimmed), `is_admin` (bool, default false)
- `created_at`, `deleted_at` (soft delete; a removed member's email stays taken)

### books

- `id`, `title`, `author` (non-blank; unique on trimmed, lowercased title + author)
- `created_by` -> users, `created_at`

### book_files

- `id`, `book_id` -> books, `format` (`epub` | `pdf` | `mobi`), `storage_path` (unique Supabase object path)
- `size_bytes` (> 0), `uploaded_by` -> users, `created_at`
- Unique `(book_id, format)`

### proposals

- `id`, `book_id` -> books, `proposed_by` -> users, `pitch` (text, nullable), `created_at`
- `status` enum `proposal_status`: `reading_proposal` -> `currently_reading` -> `already_read`
- At most one `reading_proposal` per book; at most one `currently_reading` overall (assumes one book at a time)
- Never deleted, never withdrawn. A read book can be proposed again.

### votes

- PK `(proposal_id, user_id)`, `created_at`. Toggling is insert or delete.

### club_readings

- `id`, `proposal_id` (unique, not null), `book_id` (composite FK `(proposal_id, book_id)` -> proposals)
- `starts_on`, `ends_on` (dates, `ends_on >= starts_on`), `created_by` -> users, `created_at`
- No status column; status comes from its proposal.

### meetings

- `id`, `club_reading_id` -> club_readings, `scheduled_at` (timestamptz), `location` (text, nullable)
- `created_by` -> users, `created_at`

### attendances

- `id`, `meeting_id` -> meetings, `user_id` -> users, `confirmed_by` -> users, `confirmed_at`
- Unique `(meeting_id, user_id)`. Un-confirming deletes the row, so re-confirming creates a new id and a new award.

### comments

- `id`, `book_id` -> books, `user_id` -> users, `body` (1-5000 chars trimmed)
- `created_at`, `edited_at`, `deleted_at` (soft delete)

### ratings

- PK `(book_id, user_id)`, `score` smallint 1-10, `created_at`, `updated_at`

### xp_events (append-only ledger)

- `id`, `user_id` -> users, `rule_key` (free text: `proposal_created`, `attendance_confirmed`)
- `source_type` (`proposal`, `attendance`), `source_id` (no FK), `points` (non-zero int)
- `reverses_event_id` (unique self-FK; an award is reversed at most once), `created_at`
- Partial unique `(user_id, rule_key, source_type, source_id)` on awards stops double payouts
- A trigger blocks UPDATE and DELETE. Mistakes are fixed with a reversing row.

### Views

- `user_xp` - total XP per active user. The level is derived from it in Go.
- `proposal_vote_counts` - votes per `reading_proposal`, excluding removed users.

### Rules the Go code enforces (in one transaction each)

- **Last admin:** `select ... where is_admin and deleted_at is null order by id for update`, refuse if the target is the only one, then update.
- **Pick a book:** set the proposal to `currently_reading` and insert its `club_readings` row together.
- **Add a book directly:** create the proposal and the reading together.
- **Voting:** only on `reading_proposal` proposals.
- **Duplicate proposal:** a unique violation on the live-proposal index is recorded as a vote instead.
- **Remove member:** set `deleted_at`; their comments, votes, and XP history stay.

Not stored: plain-text passwords, reading progress, books read per member.
Calculated: total XP and level, vote counts, average rating.

> Locked: later features depend on the proposal status lifecycle, the XP ledger
> shape (`rule_key` / `source_type` / `source_id`), and soft deletes.

## Tech stack

- **Go** (1.26) - API server
- **PostgreSQL** - all relational data
- **Supabase Storage** - book files, private bucket; the server issues signed download URLs
- **net/http or chi** - router (chi only if its middleware helpers are wanted)
- **pgx + sqlc** - real SQL compiled to typed Go code
- **goose** - migrations; `schema.sql` is the first one; runs at startup before serving
- **bcrypt** - password hashing; signed token checked on every request
- **OpenAPI** - the endpoint reference for the future UI
- **Go `testing`** - tests against a real Postgres
- **Docker Compose** - local API + Postgres; a **Dockerfile** for local/prod parity
- **GitHub Actions** - tests on every push; a failing test blocks the merge

## Monetization

> TODO: not covered by the plan (no monetization section).

## API surface

No UI in this repo. JSON over HTTP.

- `/v1/...` - all API endpoints. Each feature's `/feature` spec names its routes.
- `/healthz` - health check that Render pings after a deploy
- CORS allows only the future UI's origin

## Deployment

- **API:** Render web service, built from the Dockerfile; Render's default URL first, custom domain later
- **Trigger:** push to `main` -> Render auto-deploys; GitHub Actions tests gate the merge
- **Startup:** goose migrations run before the server accepts requests
- **Database:** PostgreSQL on Render (paid) or Supabase. > TODO: decide
- **Files:** Supabase Storage, private bucket
- **Env vars (names TBD):** database URL, Supabase keys, token signing key. Set in Render; never in the repo
- **Local:** Docker Compose (API + Postgres); a git-ignored `.env` and a committed `.env.example`
- **Environments:** local and production only, no staging
- **Logs:** structured JSON to stdout, read in Render's dashboard
- **Backups:** scheduled dump or the provider's backups. > TODO: decide
- **Rollback:** redeploy the previous commit
- **First admin:** a one-time command or seed that makes the owner's account an admin

## Open questions

> Resolve these in the plans, then re-run /overview.

- **Migration tool conflict:** the plan picks goose; `coding-standards.md` still defaults to `golang-migrate`.
- **Router:** net/http or chi, not yet decided.
- **Database host:** Render or Supabase.
- **Token and logout:** what kind of token is "signed"? What does log out do with a stateless token (no session table in the schema)? Do removed users' tokens stop working at once?
- **XP numbers:** points per rule and the level formula are not defined.
- **Who adds catalog books (Feature 3):** proposals need a `books` row, so do members create books when proposing, or only admins?
- **Duplicate proposal -> vote (Feature 4)** depends on voting, which is Feature 6.
- **Foundation work** (HTTP server, config, DB pool, goose + `schema.sql`, `/healthz`, Docker Compose, Dockerfile, CI) is not a build-plan item; decide whether Feature 1 absorbs it.
- **First-admin bootstrap** has no build-plan feature (likely Feature 2).
- **Library edge case:** a re-proposed, already-read book has two proposals, so it appears under two statuses.
- **CORS origin** for the future UI is unknown.
