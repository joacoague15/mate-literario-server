-- name: LockProposal :one
-- FOR UPDATE makes attendance changes on one proposal run one after another,
-- and returns the status for the picked-proposal rule. Status only moves
-- forward, so a picked proposal stays picked. No row means no such proposal.
select status
from proposals
where id = $1
for update;

-- name: ActiveUserExists :one
select exists (select 1 from users where id = $1 and deleted_at is null);

-- name: CreateAttendanceIfAbsent :one
-- Returns no row when the member is already confirmed for this proposal.
-- The attendee's name comes back with the attendance. The name joins in this
-- file have no deleted_at filter: a removed member's attendances keep their
-- name.
with a as (
    insert into attendances (proposal_id, user_id, confirmed_by)
    values (sqlc.arg(proposal_id), sqlc.arg(user_id), sqlc.arg(confirmed_by))
    on conflict (proposal_id, user_id) do nothing
    returning id, proposal_id, user_id, confirmed_by, confirmed_at
)
select a.id, a.proposal_id, a.user_id, u.display_name as user_name, a.confirmed_by, a.confirmed_at
from a
join users u on u.id = a.user_id;

-- name: GetAttendance :one
select a.id, a.proposal_id, a.user_id, u.display_name as user_name, a.confirmed_by, a.confirmed_at
from attendances a
join users u on u.id = a.user_id
where a.proposal_id = sqlc.arg(proposal_id)
  and a.user_id = sqlc.arg(user_id);

-- name: DeleteAttendance :one
-- Returns no row when the member was not confirmed.
delete from attendances
where proposal_id = $1
  and user_id = $2
returning id;

-- name: ProposalExists :one
select exists (select 1 from proposals where id = $1);

-- name: ListAttendancesByProposal :many
select a.id, a.proposal_id, a.user_id, u.display_name as user_name, a.confirmed_by, a.confirmed_at
from attendances a
join users u on u.id = a.user_id
where a.proposal_id = sqlc.arg(proposal_id)
order by a.user_id;
