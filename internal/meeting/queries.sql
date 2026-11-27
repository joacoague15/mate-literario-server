-- name: LockReadingStatus :one
-- A reading has no status of its own; it reads its proposal's. FOR SHARE OF p
-- blocks a concurrent finish (which takes FOR UPDATE) until commit, so no
-- meeting is created after the reading is marked as read.
select p.status
from club_readings r
join proposals p on p.id = r.proposal_id
where r.id = $1
for share of p;

-- name: LockMeetingReadingStatus :one
-- The same lock, reached from a meeting. No row means no such meeting.
select p.status
from meetings m
join club_readings r on r.id = m.club_reading_id
join proposals p on p.id = r.proposal_id
where m.id = $1
for share of p;

-- name: CreateMeeting :one
insert into meetings (club_reading_id, scheduled_at, location, created_by)
values (sqlc.arg(club_reading_id), sqlc.arg(scheduled_at), sqlc.narg(location),
        sqlc.arg(created_by))
returning id, club_reading_id, scheduled_at, location, created_by, created_at;

-- name: UpdateMeeting :one
update meetings
set scheduled_at = sqlc.arg(scheduled_at),
    location = sqlc.narg(location)
where id = sqlc.arg(id)
returning id, club_reading_id, scheduled_at, location, created_by, created_at;

-- name: GetMeeting :one
select id, club_reading_id, scheduled_at, location, created_by, created_at
from meetings
where id = $1;

-- name: ReadingExists :one
select exists (select 1 from club_readings where id = $1);

-- name: ListMeetingsByReading :many
select id, club_reading_id, scheduled_at, location, created_by, created_at
from meetings
where club_reading_id = $1
order by scheduled_at, id;
