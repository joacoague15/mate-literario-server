-- name: LockMeeting :one
-- FOR UPDATE makes attendance changes on one meeting run one after another.
-- No row means no such meeting.
select id
from meetings
where id = $1
for update;

-- name: ActiveUserExists :one
select exists (select 1 from users where id = $1 and deleted_at is null);

-- name: CreateAttendanceIfAbsent :one
-- Returns no row when the member is already confirmed for this meeting.
-- The attendee's name comes back with the attendance. The name joins in this
-- file have no deleted_at filter: a removed member's attendances keep their
-- name.
with a as (
    insert into attendances (meeting_id, user_id, confirmed_by)
    values (sqlc.arg(meeting_id), sqlc.arg(user_id), sqlc.arg(confirmed_by))
    on conflict (meeting_id, user_id) do nothing
    returning id, meeting_id, user_id, confirmed_by, confirmed_at
)
select a.id, a.meeting_id, a.user_id, u.display_name as user_name, a.confirmed_by, a.confirmed_at
from a
join users u on u.id = a.user_id;

-- name: GetAttendance :one
select a.id, a.meeting_id, a.user_id, u.display_name as user_name, a.confirmed_by, a.confirmed_at
from attendances a
join users u on u.id = a.user_id
where a.meeting_id = sqlc.arg(meeting_id)
  and a.user_id = sqlc.arg(user_id);

-- name: DeleteAttendance :one
-- Returns no row when the member was not confirmed.
delete from attendances
where meeting_id = $1
  and user_id = $2
returning id;

-- name: MeetingExists :one
select exists (select 1 from meetings where id = $1);

-- name: ListAttendancesByMeeting :many
select a.id, a.meeting_id, a.user_id, u.display_name as user_name, a.confirmed_by, a.confirmed_at
from attendances a
join users u on u.id = a.user_id
where a.meeting_id = sqlc.arg(meeting_id)
order by a.user_id;
