-- name: ListLibraryEntries :many
-- One row per proposal in the given status, newest first. before_id 0 means
-- the first page. The reading columns are null when the proposal has no
-- club_readings row, which is every reading_proposal. vote_count and voted
-- follow GetProposalWithVotes in internal/proposal/queries.sql: removed
-- members' votes do not count. The proposer's name is joined with no
-- deleted_at filter: a removed member's proposals keep their name.
select p.id          as proposal_id,
       p.proposed_by,
       pu.display_name as proposed_by_name,
       p.status,
       p.pitch,
       p.created_at  as proposal_created_at,
       b.id          as book_id,
       b.title,
       b.author,
       b.created_by  as book_created_by,
       b.created_at  as book_created_at,
       b.cover_url   as book_cover_url,
       r.id          as reading_id,
       r.starts_on,
       r.ends_on,
       r.created_by  as reading_created_by,
       r.created_at  as reading_created_at,
       (select count(*)
        from votes v
        join users u on u.id = v.user_id and u.deleted_at is null
        where v.proposal_id = p.id)::bigint as vote_count,
       exists (select 1
               from votes v
               where v.proposal_id = p.id
                 and v.user_id = sqlc.arg(caller_id))::boolean as voted
from proposals p
join books b on b.id = p.book_id
join users pu on pu.id = p.proposed_by
left join club_readings r on r.proposal_id = p.id
where p.status = sqlc.arg(status)::proposal_status
  and (sqlc.arg(before_id)::bigint = 0 or p.id < sqlc.arg(before_id)::bigint)
order by p.id desc
limit sqlc.arg(row_limit);
