-- A book's cover is a link to an image hosted elsewhere, set by an admin.
-- Null means no cover. The server never fetches the address. The check is a
-- backstop; the full rules live in internal/book.

-- +goose Up
alter table books
    add column cover_url text
    constraint books_cover_url_check
    check (cover_url is null
           or (cover_url ilike 'https://%' and length(cover_url) <= 2000));

-- +goose Down
alter table books drop column cover_url;
