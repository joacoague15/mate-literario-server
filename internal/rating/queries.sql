-- name: BookExists :one
select exists (select 1 from books where id = $1);

-- name: UpsertRating :exec
-- One rating per member per book: a second score replaces the first.
insert into ratings (book_id, user_id, score)
values (sqlc.arg(book_id), sqlc.arg(user_id), sqlc.arg(score))
on conflict (book_id, user_id) do update
set score = excluded.score,
    updated_at = now();

-- name: GetRatingTotals :one
-- Ratings of removed members stay stored but are not counted, like their
-- votes. The average is derived from these two integers in Go.
select count(*)::bigint as rating_count,
       coalesce(sum(r.score), 0)::bigint as score_sum
from ratings r
join users u on u.id = r.user_id
where r.book_id = $1
  and u.deleted_at is null;

-- name: GetOwnScore :one
-- No row means the member has not rated the book.
select score
from ratings
where book_id = $1
  and user_id = $2;
