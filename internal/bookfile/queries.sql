-- name: GetBookTitle :one
select title
from books
where id = $1;

-- name: UpsertBookFile :one
-- A replace keeps the row's id and path and takes the new file's size,
-- uploader, and upload time.
insert into book_files (book_id, format, storage_path, size_bytes, uploaded_by)
values ($1, $2, $3, $4, $5)
on conflict (book_id, format) do update
set size_bytes  = excluded.size_bytes,
    uploaded_by = excluded.uploaded_by,
    created_at  = now()
returning id, book_id, format, size_bytes, uploaded_by, created_at;

-- name: ListBookFiles :many
select id, book_id, format, size_bytes, uploaded_by, created_at
from book_files
where book_id = $1
order by format;

-- name: GetBookFile :one
select id, book_id, format, size_bytes, uploaded_by, created_at, storage_path
from book_files
where book_id = $1 and format = $2;
