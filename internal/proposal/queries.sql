-- name: CreateProposalIfAbsent :one
-- Returns no row when proposals_one_open_per_book already holds an open
-- proposal for this book. A missing book still fails with a foreign-key error.
insert into proposals (book_id, proposed_by, pitch)
values (sqlc.arg(book_id), sqlc.arg(proposed_by), sqlc.narg(pitch))
on conflict (book_id) where status = 'reading_proposal' do nothing
returning id, book_id, proposed_by, status, pitch, created_at;

-- name: GetOpenProposalForBook :one
select id, book_id, proposed_by, status, pitch, created_at
from proposals
where book_id = $1
  and status = 'reading_proposal';

-- name: GetProposal :one
select id, book_id, proposed_by, status, pitch, created_at
from proposals
where id = $1;
