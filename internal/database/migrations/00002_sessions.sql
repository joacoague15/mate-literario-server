-- Login sessions. One row per login; only the SHA-256 of the token is stored.
-- No expiry: a row lives until logout. A removed member's sessions are
-- rejected at lookup time by joining users.deleted_at.

-- +goose Up
create table sessions (
    id         bigint generated always as identity primary key,
    user_id    bigint      not null references users (id),
    token_hash bytea       not null unique,
    created_at timestamptz not null default now()
);

create index sessions_user_id_idx on sessions (user_id);

-- +goose Down
drop table if exists sessions;
