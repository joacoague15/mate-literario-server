-- A picked proposal holds its reading: who picked it, when, and its optional
-- dates. club_readings is removed. No production data exists; each reading is
-- copied onto its proposal only so a local dev database keeps working (the
-- code always wrote a picked proposal and its reading together, so every
-- picked proposal has one).

-- +goose Up
alter table proposals
    add column picked_by bigint references users (id),
    add column picked_at timestamptz,
    add column starts_on date,
    add column ends_on   date;

update proposals p
set picked_by = r.created_by,
    picked_at = r.created_at,
    starts_on = r.starts_on,
    ends_on   = r.ends_on
from club_readings r
where r.proposal_id = p.id;

-- The picked fields are set exactly when the proposal is past
-- reading_proposal; the dates stay optional.
alter table proposals
    add constraint proposals_picked_fields check (
        (status = 'reading_proposal'
            and picked_by is null and picked_at is null
            and starts_on is null and ends_on is null)
        or (status <> 'reading_proposal'
            and picked_by is not null and picked_at is not null)
    ),
    add constraint proposals_dates_in_order check (
        starts_on is null or ends_on is null or ends_on >= starts_on
    );

drop table club_readings;

-- Only club_readings' composite foreign key needed it.
alter table proposals drop constraint proposals_id_book_id_key;

-- +goose Down
alter table proposals add constraint proposals_id_book_id_key unique (id, book_id);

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

insert into club_readings (proposal_id, book_id, starts_on, ends_on, created_by, created_at)
select id, book_id, starts_on, ends_on, picked_by, picked_at
from proposals
where picked_by is not null
order by id;

alter table proposals
    drop constraint proposals_picked_fields,
    drop constraint proposals_dates_in_order,
    drop column picked_by,
    drop column picked_at,
    drop column starts_on,
    drop column ends_on;
