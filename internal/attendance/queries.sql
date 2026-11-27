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
insert into attendances (meeting_id, user_id, confirmed_by)
values (sqlc.arg(meeting_id), sqlc.arg(user_id), sqlc.arg(confirmed_by))
on conflict (meeting_id, user_id) do nothing
returning id, meeting_id, user_id, confirmed_by, confirmed_at;

-- name: GetAttendance :one
select id, meeting_id, user_id, confirmed_by, confirmed_at
from attendances
where meeting_id = $1
  and user_id = $2;

-- name: DeleteAttendance :one
-- Returns no row when the member was not confirmed.
delete from attendances
where meeting_id = $1
  and user_id = $2
returning id;

-- name: MeetingExists :one
select exists (select 1 from meetings where id = $1);

-- name: ListAttendancesByMeeting :many
select id, meeting_id, user_id, confirmed_by, confirmed_at
from attendances
where meeting_id = $1
order by user_id;
