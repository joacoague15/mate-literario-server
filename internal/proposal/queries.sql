-- name: CreateProposalIfAbsent :one
-- Returns no row when proposals_one_open_per_book already holds an open
-- proposal for this book. A missing book still fails with a foreign-key error.
insert into proposals (book_id, proposed_by, pitch)
values (sqlc.arg(book_id), sqlc.arg(proposed_by), sqlc.narg(pitch))
on conflict (book_id) where status = 'reading_proposal' do nothing
returning id;

-- name: GetOpenProposalForBook :one
-- FOR SHARE holds the row until commit, so its status cannot change between
-- this lookup and the caller's vote.
select id
from proposals
where book_id = $1
  and status = 'reading_proposal'
for share;

-- name: GetProposalWithVotes :one
-- vote_count follows the proposal_vote_counts rule (removed members' votes do
-- not count) but for a proposal in any status, so a closed one keeps its tally.
-- The proposer's name is joined with no deleted_at filter: a removed member's
-- proposals keep their name.
select p.id, p.book_id, p.proposed_by, pu.display_name as proposed_by_name,
       p.status, p.pitch, p.created_at,
       p.picked_by, p.picked_at, p.starts_on, p.ends_on,
       (select count(*)
        from votes v
        join users u on u.id = v.user_id and u.deleted_at is null
        where v.proposal_id = p.id)::bigint as vote_count,
       exists (select 1
               from votes v
               where v.proposal_id = p.id
                 and v.user_id = sqlc.arg(caller_id))::boolean as voted
from proposals p
join users pu on pu.id = p.proposed_by
where p.id = sqlc.arg(id);

-- name: GetProposalStatusForShare :one
-- FOR SHARE blocks a concurrent status UPDATE until commit, so a vote never
-- lands on a proposal that has already left reading_proposal.
select status
from proposals
where id = $1
for share;

-- name: InsertVote :exec
insert into votes (proposal_id, user_id)
values ($1, $2)
on conflict (proposal_id, user_id) do nothing;

-- name: DeleteVote :exec
delete from votes
where proposal_id = $1
  and user_id = $2;

-- name: GetProposalForUpdate :one
-- FOR UPDATE waits for in-flight votes (FOR SHARE) and blocks new ones until
-- commit, so no vote lands after the status changes. It also makes two
-- finishes of the same proposal run one after the other.
select id, book_id, proposed_by, status, starts_on, ends_on
from proposals
where id = $1
for update;

-- name: DeleteProposalVotes :exec
delete from votes
where proposal_id = $1;

-- name: DeleteProposal :exec
-- The caller has locked the row and checked it is reading_proposal, and has
-- deleted its votes: no foreign key cascades.
delete from proposals
where id = $1;

-- name: LockBook :exec
-- FOR UPDATE waits for inserts that reference the book (their foreign key
-- check holds a key share lock) and blocks new ones until commit, so the
-- DeleteBookIfUnused that follows sees all of them.
select id
from books
where id = $1
for update;

-- name: DeleteBookIfUnused :exec
-- Keeps a book that has another proposal, a file, or a review. A soft-deleted
-- comment still counts: its row references the book.
delete from books b
where b.id = $1
  and not exists (select 1 from proposals p where p.book_id = b.id)
  and not exists (select 1 from book_files f where f.book_id = b.id)
  and not exists (select 1 from comments c where c.book_id = b.id)
  and not exists (select 1 from ratings r where r.book_id = b.id);

-- name: GetCurrentReading :one
-- proposals_one_currently_reading allows at most one such row.
select id, book_id
from proposals
where status = 'currently_reading';

-- name: GetOpenProposalIDForBookForUpdate :one
select id
from proposals
where book_id = $1
  and status = 'reading_proposal'
for update;

-- name: BookExists :one
select exists (select 1 from books where id = $1);

-- name: PickProposal :exec
-- The status change and the picked fields are one update. It fails on
-- proposals_one_currently_reading when another reading is in progress.
update proposals
set status    = 'currently_reading',
    picked_by = sqlc.arg(picked_by)::bigint,
    picked_at = now(),
    starts_on = sqlc.narg(starts_on),
    ends_on   = sqlc.narg(ends_on)
where id = sqlc.arg(id);

-- name: CreatePickedProposal :one
-- The proposal an admin's direct add needs: already picked, with the admin
-- as proposer and picker. It fails on proposals_one_currently_reading when
-- another reading is in progress.
insert into proposals (book_id, proposed_by, status, picked_by, picked_at, starts_on, ends_on)
values (sqlc.arg(book_id), sqlc.arg(admin_id), 'currently_reading',
        sqlc.arg(admin_id), now(), sqlc.narg(starts_on), sqlc.narg(ends_on))
returning id;

-- name: FinishProposal :exec
-- A null ends_on keeps the stored date.
update proposals
set status  = 'already_read',
    ends_on = coalesce(sqlc.narg(ends_on)::date, ends_on)
where id = sqlc.arg(id);

-- name: SetProposalDates :exec
-- The caller has locked the row and checked it is picked. A null date clears
-- the stored one.
update proposals
set starts_on = sqlc.narg(starts_on),
    ends_on   = sqlc.narg(ends_on)
where id = sqlc.arg(id);
