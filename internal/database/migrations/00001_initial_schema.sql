-- Initial schema, converted from blueprint/reference/schema.sql (draft v3).
-- This migration is what actually runs; the reference file stays as design
-- documentation. Never edit this file after it has been applied anywhere:
-- put later schema changes in a new numbered migration.
--
-- Changes from the reference: goose annotations added, and the file's own
-- begin/commit removed because goose wraps each migration in a transaction.

-- +goose Up
-- Book club app: schema draft v3
-- Target: PostgreSQL 14+
--
-- Conventions
--   * bigint identity primary keys
--   * timestamptz everywhere, set by the database on insert
--   * proposals.status is a Postgres enum; other small value lists are
--     text + CHECK
--   * foreign keys use the default ON DELETE behaviour (no cascade): rows are
--     kept or soft-deleted, never silently removed with a parent
--   * updated_at / edited_at are set by the application

-- ---------------------------------------------------------------------------
-- Users
-- ---------------------------------------------------------------------------
-- An admin is a regular member with is_admin = true.
-- Removing a user is a soft delete (deleted_at), so comments, votes and XP
-- history keep a valid author.
--
-- "The last admin can never be removed" is NOT enforced here. A constraint or
-- a counting trigger cannot see uncommitted changes from another transaction,
-- so two admins demoting each other at the same time would both pass.
-- Enforce it in the application, inside one transaction:
--   1. select id from users
--        where is_admin and deleted_at is null
--        order by id for update;          -- serialises concurrent changes
--   2. refuse if the target is the only row returned
--   3. update the target
create table users (
    id            bigint generated always as identity primary key,
    email         text        not null,
    password_hash text        not null,
    display_name  text        not null
                  check (length(btrim(display_name)) between 1 and 60),
    is_admin      boolean     not null default false,
    created_at    timestamptz not null default now(),
    deleted_at    timestamptz
);

-- Case-insensitive, and it includes soft-deleted users on purpose:
-- a removed person cannot sign up again with the same email.
create unique index users_email_key on users (lower(email));

-- ---------------------------------------------------------------------------
-- Books (catalog)
-- ---------------------------------------------------------------------------
-- A book exists whether or not the club ever reads it.
create table books (
    id         bigint generated always as identity primary key,
    title      text        not null check (length(btrim(title)) > 0),
    author     text        not null check (length(btrim(author)) > 0),
    created_by bigint      not null references users (id),
    created_at timestamptz not null default now()
);

create unique index books_title_author_key
    on books (lower(btrim(title)), lower(btrim(author)));

-- Files live in Supabase Storage; the database keeps only the object path.
-- The Go server creates a short-lived signed URL for each download.
create table book_files (
    id           bigint generated always as identity primary key,
    book_id      bigint      not null references books (id),
    format       text        not null check (format in ('epub', 'pdf', 'mobi')),
    storage_path text        not null unique,
    size_bytes   bigint      not null check (size_bytes > 0),
    uploaded_by  bigint      not null references users (id),
    created_at   timestamptz not null default now(),
    unique (book_id, format)
);

-- ---------------------------------------------------------------------------
-- Proposals and votes
-- ---------------------------------------------------------------------------
-- proposals.status is the single place that says where a book is in the
-- club's life:
--   reading_proposal   proposed, collecting votes
--   currently_reading  an admin picked it; the club is reading it now
--   already_read       the club finished it
-- A proposal cannot be withdrawn: once created, the row is never deleted.
create type proposal_status as enum
    ('reading_proposal', 'currently_reading', 'already_read');

create table proposals (
    id          bigint generated always as identity primary key,
    book_id     bigint          not null references books (id),
    proposed_by bigint          not null references users (id),
    status      proposal_status not null default 'reading_proposal',
    pitch       text,
    created_at  timestamptz     not null default now(),
    unique (id, book_id)    -- target of the composite FK in club_readings
);

-- One live proposal per book: a second proposal for the same book fails,
-- and the application turns it into a vote instead. A book the club already
-- read can be proposed again.
create unique index proposals_one_open_per_book
    on proposals (book_id) where status = 'reading_proposal';

-- ASSUMPTION: the club reads one book at a time. Drop this index if not.
create unique index proposals_one_currently_reading
    on proposals ((true)) where status = 'currently_reading';

create index proposals_proposed_by_idx on proposals (proposed_by);

-- A vote is a row; toggling is insert / delete. No counter column, so there
-- is no lost-update race: counts come from the rows.
-- "Only proposals in reading_proposal status can be voted on" is an
-- application rule.
create table votes (
    proposal_id bigint      not null references proposals (id),
    user_id     bigint      not null references users (id),
    created_at  timestamptz not null default now(),
    primary key (proposal_id, user_id)
);

create index votes_user_id_idx on votes (user_id);

-- ---------------------------------------------------------------------------
-- Club readings, meetings, attendance
-- ---------------------------------------------------------------------------
-- A club reading is one time the club reads a book: its dates and meetings.
-- It is created in the same transaction that moves the proposal to
-- currently_reading. It has no status of its own: read it from the proposal,
-- so the two can never disagree.
-- An admin adding a book nobody proposed creates the proposal and the
-- reading together.
create table club_readings (
    id          bigint generated always as identity primary key,
    proposal_id bigint      not null unique,
    book_id     bigint      not null references books (id),
    starts_on   date,
    ends_on     date,
    created_by  bigint      not null references users (id),
    created_at  timestamptz not null default now(),
    check (starts_on is null or ends_on is null or ends_on >= starts_on),
    -- The reading's book must be the proposal's book.
    foreign key (proposal_id, book_id) references proposals (id, book_id)
);

create index club_readings_book_id_idx on club_readings (book_id);

create table meetings (
    id              bigint generated always as identity primary key,
    club_reading_id bigint      not null references club_readings (id),
    scheduled_at    timestamptz not null,
    location        text,
    created_by      bigint      not null references users (id),
    created_at      timestamptz not null default now()
);

create index meetings_reading_idx on meetings (club_reading_id, scheduled_at);

-- A row means "an admin confirmed this member attended".
-- Un-confirming deletes the row and writes a reversing XP event.
-- The surrogate id is what XP events point at, so confirming again later
-- creates a new row, a new id, and a new award.
create table attendances (
    id           bigint generated always as identity primary key,
    meeting_id   bigint      not null references meetings (id),
    user_id      bigint      not null references users (id),
    confirmed_by bigint      not null references users (id),
    confirmed_at timestamptz not null default now(),
    unique (meeting_id, user_id)
);

create index attendances_user_id_idx on attendances (user_id);

-- ---------------------------------------------------------------------------
-- Comments and ratings
-- ---------------------------------------------------------------------------
create table comments (
    id         bigint generated always as identity primary key,
    book_id    bigint      not null references books (id),
    user_id    bigint      not null references users (id),
    body       text        not null
               check (length(btrim(body)) between 1 and 5000),
    created_at timestamptz not null default now(),
    edited_at  timestamptz,
    deleted_at timestamptz
);

create index comments_book_idx on comments (book_id, created_at);

create table ratings (
    book_id    bigint      not null references books (id),
    user_id    bigint      not null references users (id),
    score      smallint    not null check (score between 1 and 10),
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    primary key (book_id, user_id)
);

-- ---------------------------------------------------------------------------
-- XP ledger
-- ---------------------------------------------------------------------------
-- Append-only. Points are never edited; a mistake is fixed with a second row
-- that reverses the first.
--
--   rule_key     which rule paid out, e.g. 'proposal_created',
--                'attendance_confirmed'. Free text on purpose: a new rule is
--                new Go code, not a migration.
--   source_type  what triggered it: 'proposal', 'attendance', ...
--   source_id    id of that row. No foreign key (it points at different
--                tables), and the source may be deleted later.
create table xp_events (
    id                bigint generated always as identity primary key,
    user_id           bigint      not null references users (id),
    rule_key          text        not null,
    source_type       text        not null,
    source_id         bigint      not null,
    points            integer     not null check (points <> 0),
    reverses_event_id bigint      unique references xp_events (id),
    created_at        timestamptz not null default now()
);

-- Idempotency: one award per user, rule and source. A retried request or a
-- double click hits this index instead of paying twice.
create unique index xp_events_one_award_per_source
    on xp_events (user_id, rule_key, source_type, source_id)
    where reverses_event_id is null;

-- reverses_event_id is UNIQUE above, so an award can be reversed only once.

create index xp_events_user_idx on xp_events (user_id);

-- +goose StatementBegin
create function xp_events_append_only() returns trigger
language plpgsql as $$
begin
    raise exception 'xp_events is append-only: insert a reversing event instead';
end;
$$;
-- +goose StatementEnd

create trigger xp_events_no_update_delete
    before update or delete on xp_events
    for each row execute function xp_events_append_only();

-- ---------------------------------------------------------------------------
-- Read models
-- ---------------------------------------------------------------------------
-- Total XP per active user. The level is derived from total_xp in Go.
create view user_xp as
select u.id                               as user_id,
       coalesce(sum(e.points), 0)::bigint as total_xp
from users u
left join xp_events e on e.user_id = u.id
where u.deleted_at is null
group by u.id;

-- Vote count per live proposal. Votes from removed users do not count.
create view proposal_vote_counts as
select p.id        as proposal_id,
       count(u.id) as vote_count
from proposals p
left join votes v on v.proposal_id = p.id
left join users u on u.id = v.user_id and u.deleted_at is null
where p.status = 'reading_proposal'
group by p.id;

-- +goose Down
drop view if exists proposal_vote_counts;
drop view if exists user_xp;
drop table if exists xp_events;
drop function if exists xp_events_append_only();
drop table if exists ratings;
drop table if exists comments;
drop table if exists attendances;
drop table if exists meetings;
drop table if exists club_readings;
drop table if exists votes;
drop table if exists proposals;
drop type if exists proposal_status;
drop table if exists book_files;
drop table if exists books;
drop table if exists users;
