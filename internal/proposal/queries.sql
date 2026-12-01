-- name: CreateProposalIfAbsent :one
-- Returns no row when proposals_one_open_per_book already holds an open
-- proposal for this book. A missing book still fails with a foreign-key error.
insert into proposals (book_id, proposed_by, pitch)
values (sqlc.arg(book_id), sqlc.arg(proposed_by), sqlc.narg(pitch))
on conflict (book_id) where status = 'reading_proposal' do nothing
returning id, book_id, proposed_by, status, pitch, created_at;

-- name: GetOpenProposalForBook :one
-- FOR SHARE holds the row until commit, so its status cannot change between
-- this lookup and the caller's vote.
select id, book_id, proposed_by, status, pitch, created_at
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
