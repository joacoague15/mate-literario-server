# Book club app: database

PostgreSQL schema for the book club app. This file explains the model.
`schema.sql` is the source of truth: if the two ever disagree, the SQL wins
and this file needs updating.

- **Schema:** `schema.sql` (draft v3)
- **Full diagram:** paste `schema.dbml` into [dbdiagram.io](https://dbdiagram.io)
- **Stack:** Go, PostgreSQL on Render, book files in Supabase Storage

## Diagram

```mermaid
erDiagram
  users ||--o{ proposals : proposes
  users ||--o{ votes : casts
  users ||--o{ attendances : attends
  users ||--o{ comments : writes
  users ||--o{ ratings : gives
  users ||--o{ xp_events : earns
  books ||--o{ book_files : has
  books ||--o{ proposals : "proposed as"
  books ||--o{ comments : has
  books ||--o{ ratings : has
  proposals ||--o{ votes : receives
  proposals ||--o{ attendances : "attended by"
  users {
    bigint id PK
    text email UK
    text password_hash
    text display_name
    boolean is_admin
    timestamptz deleted_at
  }
  books {
    bigint id PK
    text title
    text author
    bigint created_by FK
  }
  book_files {
    bigint id PK
    bigint book_id FK
    text format
    text storage_path UK
    bigint size_bytes
    bigint uploaded_by FK
  }
  proposals {
    bigint id PK
    bigint book_id FK
    bigint proposed_by FK
    proposal_status status
    text pitch
    bigint picked_by FK
    timestamptz picked_at
    date starts_on
    date ends_on
  }
  votes {
    bigint proposal_id PK,FK
    bigint user_id PK,FK
  }
  attendances {
    bigint id PK
    bigint proposal_id FK
    bigint user_id FK
    bigint confirmed_by FK
    timestamptz confirmed_at
  }
  comments {
    bigint id PK
    bigint book_id FK
    bigint user_id FK
    text body
    timestamptz edited_at
    timestamptz deleted_at
  }
  ratings {
    bigint book_id PK,FK
    bigint user_id PK,FK
    smallint score
  }
  xp_events {
    bigint id PK
    bigint user_id FK
    text rule_key
    text source_type
    bigint source_id
    integer points
    bigint reverses_event_id FK
  }
```

The diagram leaves out `created_at` columns, the lines for audit columns
(`created_by`, `uploaded_by`, `confirmed_by`, `picked_by`, all pointing at
`users`), and the
self-reference on `xp_events.reverses_event_id`.

## Tables

| Table | What one row is |
|---|---|
| `users` | A member. An admin is a member with `is_admin = true`. |
| `books` | A book in the catalog, whether or not the club ever reads it. |
| `book_files` | A downloadable file of a book (epub, pdf or mobi). Stores the Supabase path only. |
| `proposals` | A member recommending a book. Its `status` tracks the book's life in the club; once picked it is a club reading and holds who picked it, when, and its dates. |
| `votes` | One member's vote for one proposal. |
| `attendances` | An admin confirming a member took part in a picked proposal's book. |
| `comments` | A member's comment on a book; at most one live comment per member per book. |
| `ratings` | A member's score for a book, 1 to 10. |
| `xp_events` | One line in the XP ledger: points given or reversed. |

Views:

| View | What it returns |
|---|---|
| `user_xp` | Total XP per active member. The level is derived from it in Go. |
| `proposal_vote_counts` | Vote count per proposal still in `reading_proposal`. Votes from removed members do not count. |

## Relationships

- A **user** makes many proposals, votes, comments and ratings, has many
  attendances, and earns many XP events.
- A **book** has many files, proposals, comments and ratings.
- A **proposal** belongs to one book and one member, and receives many votes
  and many attendances.
- A picked **proposal** is one **club reading**: one proposal is one reading,
  and a read book proposed again is a new proposal.
- An **attendance** links one member to one picked proposal; users and
  proposals are many-to-many through it.

## Book lifecycle

`proposals.status` is the only place that says where a book is in the club's
life.

| Status | Meaning | Picked fields (`picked_by`, `picked_at`, `starts_on`, `ends_on`) |
|---|---|---|
| `reading_proposal` | Proposed, collecting votes | All null |
| `currently_reading` | An admin picked it; the club is reading it | `picked_by` and `picked_at` set; dates optional |
| `already_read` | The club finished it | `picked_by` and `picked_at` set; dates optional |

An admin can delete a proposal only while it is `reading_proposal`. A picked
proposal is never deleted, and members cannot withdraw their own. The book is
deleted with its proposal unless it has another proposal, a file, a comment
(even a deleted one), or a rating.

## Rules the database enforces

| Rule | How |
|---|---|
| One account per email, ignoring case | Unique index on `lower(email)` |
| No duplicate books | Unique index on trimmed, lowercased title and author |
| One file per book per format | Unique on `(book_id, format)` |
| One live proposal per book | Partial unique index on `book_id` where status is `reading_proposal` |
| One book being read at a time | Partial unique index where status is `currently_reading` |
| One vote per member per proposal | Primary key `(proposal_id, user_id)` |
| Picked fields set exactly when a proposal is past `reading_proposal` | Check `proposals_picked_fields` |
| A reading never ends before it starts | Check `proposals_dates_in_order` |
| One attendance per member per proposal | Unique `attendances_one_per_member` on `(proposal_id, user_id)` |
| One rating per member per book, scored 1 to 10 | Primary key `(book_id, user_id)` plus a check |
| One live comment per member per book | Partial unique index `comments_one_live_per_member` on `(book_id, user_id)` where `deleted_at` is null |
| No double XP for the same thing | Partial unique index on `(user_id, rule_key, source_type, source_id)` |
| An XP award is reversed at most once | Unique on `reverses_event_id` |
| The XP ledger is never edited | Trigger blocks update and delete on `xp_events` |
| No hard delete of a member with history | Foreign keys without cascade |

## Rules the Go code enforces

The database cannot guarantee these on its own, so each one runs inside a
single transaction.

- **The last admin can never be removed or demoted.** Lock the admin rows with
  `select ... for update`, refuse if the target is the only one, then update.
  A constraint cannot see another transaction's uncommitted change, so two
  admins demoting each other at the same moment would both pass without the
  lock.
- **Picking a book.** Moving a proposal to `currently_reading` and setting its
  picked fields happen in one update.
- **An admin adding a book nobody proposed.** Creates the proposal already
  picked.
- **Voting.** Only proposals in `reading_proposal` can be voted on.
- **Deleting a proposal.** Only proposals in `reading_proposal` can be deleted.
  The proposal row is locked first, then its votes and the proposal are
  deleted and the proposer's XP award is reversed. Then the book row is locked
  and deleted if nothing else references it.
- **Attendance.** Only proposals in `currently_reading` or `already_read` can
  get one. The proposal row is locked first, so attendance changes on one
  proposal run one after another.
- **Removing a member.** Soft delete: set `users.deleted_at`. Their comments,
  votes and XP history stay.
- **A second proposal for a book that already has a live one.** The insert
  fails on the unique index, and the app records it as a vote instead.

## XP ledger

`xp_events` works like a bank statement: lines are added, never erased.

| Column | Meaning | Example |
|---|---|---|
| `rule_key` | Why the points were given | `attendance_confirmed` |
| `source_type` | What kind of thing triggered it | `attendance` |
| `source_id` | Which exact one | `42` |
| `points` | Amount, negative for a reversal | `20` |
| `reverses_event_id` | The row this one cancels; empty on normal rows | |

Example: an admin confirms an attendance, then un-confirms it.

| id | user | rule_key | source | points | reverses |
|---|---|---|---|---|---|
| 7 | Beto | `attendance_confirmed` | attendance 42 | +20 | |
| 8 | Beto | `attendance_confirmed` | attendance 42 | -20 | 7 |

- **Current rules:** creating a proposal, and a confirmed attendance.
- **Adding a rule:** new Go code with a new `rule_key`. No migration.
- **Idempotency:** a retried request or a double click hits the unique index
  instead of paying twice.
- **Re-confirming an attendance:** un-confirming deletes the attendance row, so
  confirming again creates a new row with a new id and a new award.
- **Level:** derived from the member's XP total, not stored.

## Decisions on record

- One club. No invites: sign-up is open, and admins remove unwanted members.
- A removed member's email stays taken, so they cannot sign up again with it.
- Comments and ratings attach to the book. New ones are allowed only once the
  club is reading it or has read it (one of its proposals is
  `currently_reading` or `already_read`). Existing ones stay; comments stay
  editable and deletable, but an existing rating on such a book cannot be
  changed.
- No reading progress and no "books read" stat. The profile shows books
  attended (confirmed attendances), books rated, XP and level.
- No meetings: attendance is recorded per book, not per meeting, and no
  meeting dates or places are stored.
- Farming XP by making many proposals is accepted.
- Book files are private in Supabase Storage. The Go server issues a
  short-lived signed link per download.

## Deferred

- Reminders
- Native mobile app
- More XP rules
