-- name: GetReading :one
-- A reading has no status of its own; it reads its proposal's.
select r.id, r.proposal_id, r.book_id, p.status, r.starts_on, r.ends_on,
       r.created_by, r.created_at
from club_readings r
join proposals p on p.id = r.proposal_id
where r.id = $1;

-- name: GetReadingIDByProposal :one
select id
from club_readings
where proposal_id = $1;

-- name: GetCurrentReading :one
-- proposals_one_currently_reading allows at most one such row.
select r.id, r.book_id
from club_readings r
join proposals p on p.id = r.proposal_id
where p.status = 'currently_reading';

-- name: LockReadingProposal :one
-- FOR UPDATE OF p holds the proposal row until commit, so two finishes of the
-- same reading run one after the other.
select p.id as proposal_id, p.status, r.starts_on
from club_readings r
join proposals p on p.id = r.proposal_id
where r.id = $1
for update of p;

-- name: GetProposalForUpdate :one
-- FOR UPDATE waits for in-flight votes (FOR SHARE) and blocks new ones until
-- commit, so no vote lands after the status changes.
select id, book_id, status
from proposals
where id = $1
for update;

-- name: GetOpenProposalIDForBookForUpdate :one
select id
from proposals
where book_id = $1
  and status = 'reading_proposal'
for update;

-- name: BookExists :one
select exists (select 1 from books where id = $1);

-- name: MarkProposalCurrentlyReading :exec
-- Fails on proposals_one_currently_reading when another reading is in progress.
update proposals
set status = 'currently_reading'
where id = $1;

-- name: MarkProposalAlreadyRead :exec
update proposals
set status = 'already_read'
where id = $1;

-- name: CreateReadingProposal :one
-- The proposal an admin's direct add needs to carry the reading's status. It
-- fails on proposals_one_currently_reading when another reading is in progress.
insert into proposals (book_id, proposed_by, status)
values (sqlc.arg(book_id), sqlc.arg(proposed_by), 'currently_reading')
returning id;

-- name: CreateReading :one
insert into club_readings (proposal_id, book_id, starts_on, ends_on, created_by)
values (sqlc.arg(proposal_id), sqlc.arg(book_id), sqlc.narg(starts_on),
        sqlc.narg(ends_on), sqlc.arg(created_by))
returning id;

-- name: SetReadingEndsOn :exec
update club_readings
set ends_on = sqlc.arg(ends_on)
where id = sqlc.arg(id);
