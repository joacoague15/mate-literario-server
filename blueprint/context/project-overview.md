# Mate Literario Server - Project Overview

<!-- blueprint:source-hash 4ddc002da9d8b0f5a8562a12d4a1893f870679d5aaad5ec79567ce7cb3b6f509 -->

> Go JSON API and PostgreSQL database for one friends' book club: books,
> proposals, votes, attendance, XP, and book file downloads.

## Problem

Today the club's activity has no single home: what was read, what's next, who
came, and where the book file lives. This backend records books, proposals,
votes, and attendance, and serves the book files. XP and levels reward
showing up and proposing books.

Secondary goal: a practice ground for SOLID, design patterns, SQL, and
concurrency in Go. Scope is API and database only; there is no UI here.
Endpoints must be simple enough that a UI can be built later without asking how
they work.

## Users

| User | Needs |
|---|---|
| Member | View the library, propose, vote, comment, rate, download files, see their profile |
| Admin | A member with `is_admin`. Also picks the next book, finishes a book, adds books directly, deletes open proposals, edits books and reading dates, uploads files, confirms or un-confirms attendance, removes members, grants or revokes admin |
| Future UI developer | The direct consumer of the API; needs consistent endpoints and an OpenAPI reference |

- Access tiers: anonymous (sign up, log in only), member, admin.
- One club. Sign-up is open; admins remove unwanted members.
- Not for other clubs or the general public.

## Features

Build order from `blueprint/build-plan.md`. Headline loop: **propose -> vote ->
admin picks -> attendance -> XP**.

1. **Accounts** - split into:
   - **1a. Foundation** - HTTP server, config, Postgres pool, goose migrations from `schema.sql`, `/healthz`, Docker Compose.
   - **1b. Accounts** - sign up, log in, log out; bcrypt passwords; session token checked on every request.
2. **Roles and user management** - grant or revoke admin, remove (soft-delete) members; the last admin is protected.
3. **Book catalog** - add books and view a book's details.
4. **Proposals** - recommend a book with a pitch; one live proposal per book.
5. **XP ledger** - automatic points for a proposal, with no double awards.
6. **Voting** - vote or unvote on proposals in `reading_proposal`, with vote counts.
7. **Club readings** - admins pick a proposal to read now, mark it as read, or add a book directly. *(The `club_readings` table is folded into proposals by 25.)*
8. **Library** - list books by status: proposed, currently reading, already read.
9. **Meetings** - admins create and edit meetings for the current book. *(Removed by 24.)*
10. **Attendance** - admins confirm or un-confirm attendance; XP awarded and reversed. *(Re-attached to proposals by 24.)*
11. **Profile** - a member's meetings attended, total XP, and level. *(Counts books attended after 24.)*
12. **Comments** - add, edit, and delete your own comments on a book.
13. **Ratings** - score a book from 1 to 10; the book shows its average.
14. **Book files** - admins upload a file (epub, pdf, mobi); members download through a short-lived signed link.
15. **API reference review** - a final consistency pass over every endpoint and the OpenAPI file.

Before the UI (features 1-15 are built):

16. **CORS** - the UI's address may call the API from a browser; no other address may.
17. **Current member** - an endpoint that returns the logged-in member.
18. **Member names** - responses show the display name of who proposed each book and who attended each meeting. *(Attendees per book after 24.)*
19. **Book covers** - a cover image for each book, shown with the book.

After the UI review:

20. **One comment per book** - each member has at most one live comment per book; a second one is refused.
21. **Public reviews** - the rating summary lists every member's score and comment for the book.
22. **Review read books only** - a book can be rated or commented on only once the club is reading it or has read it; a book that is only proposed is refused, and existing ratings and comments stay.
23. **Ratings on the profile** - a member's profile shows how many books they rated, with an index for counting ratings by member.

Data model simplification (built):

24. **Attendance per book** - attendance attaches to a picked proposal (`currently_reading` or `already_read`), one per member per proposal. Only admins confirm or un-confirm; any member can see who attended. The `meetings` table, `internal/meeting`, and its endpoints are removed. The profile counts books attended.
25. **Fold readings into proposals** - a picked proposal holds who picked it, when, and its start and end dates. The `club_readings` table is removed, and the reading endpoints address the proposal.

Admin corrections (next):

26. **Delete proposals** - an admin deletes a proposal still in `reading_proposal`. Its votes are deleted and the proposer's XP for it is reversed. A picked or finished proposal is refused. The book is deleted with the proposal unless it has another proposal, a file, or a review.
27. **Edit books and reading dates** - an admin corrects a book's title and author, and sets, changes, or clears a picked proposal's `starts_on` and `ends_on`, through two separate endpoints. A title and author another book already has is refused, as are dates on a proposal not picked yet. The cover keeps its existing endpoint.

Not in the MVP: UI, reminders, more XP rules, native mobile.

## Data model

Source of truth: `blueprint/reference/schema.sql` (draft v3, PostgreSQL 14+),
explained in `blueprint/reference/schema.md`. The plan makes `schema.sql` the
first goose migration. If this summary and the SQL disagree, the SQL wins.

Features 24 and 25 are built, so this section describes the live schema.
Features 26 and 27 need no schema change.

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
- `status` enum `proposal_status`: `reading_proposal` -> `currently_reading` -> `already_read`; status only moves forward
- Once picked (feature 25): `picked_by` -> users, `picked_at` (timestamptz), `starts_on`, `ends_on` (dates, nullable, `ends_on >= starts_on`). Picked fields are set exactly when status is past `reading_proposal`
- At most one `reading_proposal` per book; at most one `currently_reading` overall (assumes one book at a time)
- Only a `reading_proposal` can be deleted, by an admin (feature 26); a picked proposal is never deleted. A read book can be proposed again as a new proposal, so one proposal is one reading.

### votes

- PK `(proposal_id, user_id)`, `created_at`. Toggling is insert or delete.

### attendances (join table: users <-> picked proposals)

- `id`, `proposal_id` -> proposals, `user_id` -> users, `confirmed_by` -> users, `confirmed_at`
- Unique `(proposal_id, user_id)`: one attendance per member per proposal; a proposal has many attendances
- Only for proposals in `currently_reading` or `already_read` (Go rule)
- Confirm and un-confirm are admin-only; listing a proposal's attendees is open to any member
- Un-confirming deletes the row, so re-confirming creates a new id and a new award.

Removed by features 24 and 25: `meetings` (no meeting dates or places are kept) and `club_readings` (its fields move to proposals).

### comments

- `id`, `book_id` -> books, `user_id` -> users, `body` (1-5000 chars trimmed)
- One live comment per member per book: partial unique index `comments_one_live_per_member` on `(book_id, user_id)` where `deleted_at` is null; deleting frees the slot
- `created_at`, `edited_at`, `deleted_at` (soft delete)

### ratings

- PK `(book_id, user_id)`, `score` smallint 1-10, `created_at`, `updated_at`
- Index `ratings_user_id_idx` on `user_id`, for the profile's `books_rated` count

### xp_events (append-only ledger)

- `id`, `user_id` -> users, `rule_key` (free text: `proposal_created`, `attendance_confirmed`)
- `source_type` (`proposal`, `attendance`), `source_id` (no FK), `points` (non-zero int)
- `reverses_event_id` (unique self-FK; an award is reversed at most once), `created_at`
- Partial unique `(user_id, rule_key, source_type, source_id)` on awards stops double payouts
- A trigger blocks UPDATE and DELETE. Mistakes are fixed with a reversing row.

### sessions

- One row per login: `id`, `user_id` -> users, `token_hash` (only a hash of the token is stored, unique), `created_at`
- No expiry; deleted on logout. Tokens of a removed member (`users.deleted_at` set) stop working immediately.

### Views

- `user_xp` - total XP per active user. The level is derived from it in Go.
- `proposal_vote_counts` - votes per `reading_proposal`, excluding removed users.

### Rules the Go code enforces (in one transaction each)

- **Last admin:** `select ... where is_admin and deleted_at is null order by id for update`, refuse if the target is the only one, then update.
- **Pick a book:** set the proposal to `currently_reading` and set its picked fields in the same update.
- **Add a book directly:** create the proposal already picked.
- **Attendance:** confirm only on a picked proposal; a status read is enough because status never moves back.
- **Voting:** only on `reading_proposal` proposals.
- **Duplicate proposal:** a unique violation on the live-proposal index is recorded as a vote instead.
- **Remove member:** set `deleted_at`; their comments, votes, and XP history stay.

Not stored: plain-text passwords, plain-text session tokens, reading progress, books read per member.
Calculated: total XP and level, vote counts, average rating.

> Locked: later features depend on the proposal status lifecycle, the XP ledger
> shape (`rule_key` / `source_type` / `source_id`), and soft deletes.

## Tech stack

- **Go** (1.26) - API server
- **PostgreSQL** - all relational data
- **Supabase Storage** - book files, private bucket; the server issues signed download URLs
- **net/http** - router (`ServeMux` method patterns; decided in Feature 1a, the plan lists chi as optional)
- **pgx + sqlc** - real SQL compiled to typed Go code
- **goose** - migrations embedded in the binary; `schema.sql` is the first one; runs at startup before serving
- **bcrypt** - password hashing; any non-empty password up to 72 bytes, no strength rules
- **Session tokens** - random token returned at login, sent as `Authorization: Bearer <token>`; no expiry, valid until logout
- **OpenAPI** - the endpoint reference for the future UI
- **Go `testing`** - tests against a real Postgres
- **Docker Compose** - local API + Postgres; a **Dockerfile** for local/prod parity
- **GitHub Actions** - tests on every push; a failing test blocks the merge

## Monetization

> TODO: not covered by the plan (no monetization section).

## API surface

No UI in this repo. JSON over HTTP.

- `/v1/...` - all API endpoints. Each feature's `/feature` spec names its routes.
- `/healthz` - health check that Render pings after a deploy; `/readyz` also checks the database
- CORS allows only the future UI's origin

## Deployment

- **API:** Render web service, built from the Dockerfile; Render's default URL first, custom domain later
- **Trigger:** push to `main` -> Render auto-deploys; GitHub Actions tests gate the merge
- **Startup:** goose migrations run before the server accepts requests
- **Database:** PostgreSQL on Render (paid) or Supabase. > TODO: decide
- **Files:** Supabase Storage, private bucket
- **Env vars:** `DATABASE_URL`, `PORT` (Render sets it), Supabase keys (names TBD). Set in Render; never in the repo
- **Local:** Docker Compose (API + Postgres); a git-ignored `.env` and a committed `.env.example`
- **Environments:** local and production only, no staging
- **Logs:** structured JSON to stdout, read in Render's dashboard
- **Backups:** scheduled dump or the provider's backups. > TODO: decide
- **Rollback:** redeploy the previous commit
- **First admin:** a one-time command or seed that makes the owner's account an admin

## Open questions

> Resolve these in the plans, then re-run /overview.

- **Database host:** Render or Supabase.
- **XP numbers:** points per rule and the level formula are not defined.
- **Who adds catalog books (Feature 3):** proposals need a `books` row, so do members create books when proposing, or only admins?
- **Duplicate proposal -> vote (Feature 4)** depends on voting, which is Feature 6.
- **First-admin bootstrap** has no build-plan feature (likely Feature 2).
- **Library edge case:** a re-proposed, already-read book has two proposals, so it appears under two statuses.
- **CORS origin** for the future UI is unknown (needed by Feature 16).
- **Books attended vs "books read" (Feature 24):** the plan's "Not stored" list excludes "books read per member", and `schema.md` says there is no "books read" stat. The profile's "books attended" is a count of confirmed attendances, not reading progress. Confirm the wording is intended.
- **Book covers (Feature 19):** who sets a cover (member or admin), whether it is an upload or an external URL, and how it is served are not decided; the plan has no cover data yet.
