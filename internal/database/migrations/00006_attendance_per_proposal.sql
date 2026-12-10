-- Attendance attaches to a picked proposal instead of a meeting, and meetings
-- are removed. No production data exists, so attendance rows are not carried
-- over. The table is altered in place, not dropped and recreated, so its
-- identity sequence keeps counting: attendance ids are never reused, and XP
-- events already keyed by an old id can never collide with a new attendance.
-- "Only a currently_reading or already_read proposal" is a Go rule.

-- +goose Up
delete from attendances;

alter table attendances
    drop column meeting_id,
    add column proposal_id bigint not null references proposals (id),
    add constraint attendances_one_per_member unique (proposal_id, user_id);

drop table meetings;

-- +goose Down
create table meetings (
    id              bigint generated always as identity primary key,
    club_reading_id bigint      not null references club_readings (id),
    scheduled_at    timestamptz not null,
    location        text,
    created_by      bigint      not null references users (id),
    created_at      timestamptz not null default now()
);

create index meetings_reading_idx on meetings (club_reading_id, scheduled_at);

delete from attendances;

alter table attendances
    drop column proposal_id,
    add column meeting_id bigint not null references meetings (id),
    add constraint attendances_meeting_id_user_id_key unique (meeting_id, user_id);
