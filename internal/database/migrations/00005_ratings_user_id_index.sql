-- The profile counts a member's ratings (books_rated). The ratings primary key
-- leads with book_id, so it cannot serve a lookup by member; this index does.

-- +goose Up
create index ratings_user_id_idx on ratings (user_id);

-- +goose Down
drop index ratings_user_id_idx;
