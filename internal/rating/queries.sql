-- name: BookExists :one
select exists (select 1 from books where id = $1);

-- name: GetBookReviewability :one
-- A book is reviewable once any of its proposals is being read or was read.
-- Picked proposals are never deleted and only move forward, so a reviewable
-- book stays reviewable.
select exists (select 1 from books b where b.id = sqlc.arg(book_id))::boolean as book_exists,
       exists (select 1 from proposals p
               where p.book_id = sqlc.arg(book_id)
                 and p.status in ('currently_reading', 'already_read'))::boolean as reviewable;

-- name: UpsertRating :exec
-- One rating per member per book: a second score replaces the first.
insert into ratings (book_id, user_id, score)
values (sqlc.arg(book_id), sqlc.arg(user_id), sqlc.arg(score))
on conflict (book_id, user_id) do update
set score = excluded.score,
    updated_at = now();

-- name: ListBookReviews :many
-- One row per active member who rated the book, commented on it, or both.
-- The whole rating summary (count, average, the caller's score) is derived
-- from these rows, so it always agrees with the list. Removed members are
-- left out, like their votes; soft-deleted comments never appear. The ratings
-- primary key and comments_one_live_per_member keep it to one row per member.
select u.id as user_id, u.display_name, r.score,
       c.id as comment_id, c.body as comment_body,
       c.created_at as comment_created_at, c.edited_at as comment_edited_at
from users u
left join ratings r on r.book_id = sqlc.arg(book_id) and r.user_id = u.id
left join comments c on c.book_id = sqlc.arg(book_id) and c.user_id = u.id
                    and c.deleted_at is null
where u.deleted_at is null
  and (r.user_id is not null or c.id is not null)
order by u.id;
