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

-- name: CreateComment :one
-- The author's name comes back with the comment. users has no deleted_at
-- filter anywhere in this file: a removed member's comments keep their name.
with c as (
    insert into comments (book_id, user_id, body)
    values (sqlc.arg(book_id), sqlc.arg(user_id), sqlc.arg(body))
    returning id, book_id, user_id, body, created_at, edited_at
)
select c.id, c.book_id, c.user_id, u.display_name, c.body, c.created_at, c.edited_at
from c
join users u on u.id = c.user_id;

-- name: ListCommentsByBook :many
-- Keyset page: live comments of the book with an id above after_id.
select c.id, c.book_id, c.user_id, u.display_name, c.body, c.created_at, c.edited_at
from comments c
join users u on u.id = c.user_id
where c.book_id = sqlc.arg(book_id)
  and c.deleted_at is null
  and c.id > sqlc.arg(after_id)
order by c.id
limit sqlc.arg(row_limit);

-- name: GetCommentOwner :one
-- Deleted comments are returned too; the service decides what they mean.
select user_id, deleted_at
from comments
where id = $1;

-- name: UpdateComment :one
-- Scoped by author and to live comments. No row means the comment was deleted
-- since the owner check.
with c as (
    update comments
    set body = sqlc.arg(body),
        edited_at = now()
    where comments.id = sqlc.arg(id)
      and comments.user_id = sqlc.arg(user_id)
      and comments.deleted_at is null
    returning id, book_id, user_id, body, created_at, edited_at
)
select c.id, c.book_id, c.user_id, u.display_name, c.body, c.created_at, c.edited_at
from c
join users u on u.id = c.user_id;

-- name: DeleteComment :exec
-- Soft delete, scoped like UpdateComment. Matching no row changes nothing.
update comments
set deleted_at = now()
where id = sqlc.arg(id)
  and user_id = sqlc.arg(user_id)
  and deleted_at is null;
