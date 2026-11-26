-- name: CreateBookIfAbsent :one
-- Returns no row when books_title_author_key already holds this title + author.
insert into books (title, author, created_by)
values (sqlc.arg(title), sqlc.arg(author), sqlc.arg(created_by))
on conflict ((lower(btrim(title))), (lower(btrim(author)))) do nothing
returning id, title, author, created_by, created_at;

-- name: GetBookByKey :one
select id, title, author, created_by, created_at
from books
where lower(btrim(title)) = lower(btrim(sqlc.arg(title)))
  and lower(btrim(author)) = lower(btrim(sqlc.arg(author)));

-- name: GetBook :one
select id, title, author, created_by, created_at
from books
where id = $1;
