-- A member has at most one live comment per book: their written review of it.
-- Soft-deleted comments are outside the index, so deleting a comment frees the
-- slot for a new one. internal/comment maps a violation to a 409.

-- +goose Up
create unique index comments_one_live_per_member
    on comments (book_id, user_id)
    where deleted_at is null;

-- +goose Down
drop index comments_one_live_per_member;
