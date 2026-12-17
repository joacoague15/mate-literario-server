-- name: CreateBookIfAbsent :one
-- Returns no row when books_title_author_key already holds this title + author.
insert into books (title, author, created_by)
values (sqlc.arg(title), sqlc.arg(author), sqlc.arg(created_by))
on conflict ((lower(btrim(title))), (lower(btrim(author)))) do nothing
returning id, title, author, created_by, created_at, cover_url;

-- name: GetBookByKey :one
select id, title, author, created_by, created_at, cover_url
from books
where lower(btrim(title)) = lower(btrim(sqlc.arg(title)))
  and lower(btrim(author)) = lower(btrim(sqlc.arg(author)));

-- name: GetBook :one
select id, title, author, created_by, created_at, cover_url
from books
where id = $1;

-- name: SetBookCover :one
-- A null cover_url removes the cover. Returns no row for an unknown id.
update books
set cover_url = sqlc.narg(cover_url)
where id = sqlc.arg(id)
returning id, title, author, created_by, created_at, cover_url;

-- name: UpdateBook :one
-- A null title or author keeps the stored one. It fails on
-- books_title_author_key when another book has the resulting pair. Returns no
-- row for an unknown id.
update books
set title  = coalesce(sqlc.narg(title), title),
    author = coalesce(sqlc.narg(author), author)
where id = sqlc.arg(id)
returning id, title, author, created_by, created_at, cover_url;
