-- name: CreateUser :one
insert into users (email, password_hash, display_name)
values ($1, $2, $3)
returning id, email, display_name, is_admin, created_at;

-- name: GetActiveUserByEmail :one
select id, email, password_hash, display_name, is_admin, created_at
from users
where lower(email) = lower(sqlc.arg(email))
  and deleted_at is null;

-- name: CreateSession :one
insert into sessions (user_id, token_hash)
values ($1, $2)
returning id;

-- name: GetSessionIdentity :one
select s.id as session_id, u.id as user_id, u.is_admin
from sessions s
join users u on u.id = s.user_id
where s.token_hash = $1
  and u.deleted_at is null;

-- name: DeleteSession :exec
delete from sessions
where id = $1;


-- name: ListActiveUsers :many
select id, email, display_name, is_admin, created_at
from users
where id > sqlc.arg(after_id)
  and deleted_at is null
order by id
limit sqlc.arg(row_limit);

-- name: LockActiveAdmins :many
-- Serialises every admin change: callers lock the admin rows first, in id order.
select id
from users
where is_admin
  and deleted_at is null
order by id
for update;

-- name: GetActiveUser :one
select id, email, display_name, is_admin, created_at
from users
where id = $1
  and deleted_at is null;

-- name: GetActiveUserForUpdate :one
select id, email, display_name, is_admin, created_at
from users
where id = $1
  and deleted_at is null
for update;

-- name: SetUserAdmin :one
update users
set is_admin = sqlc.arg(is_admin)
where id = sqlc.arg(id)
returning id, email, display_name, is_admin, created_at;

-- name: SoftDeleteUser :exec
update users
set deleted_at = now()
where id = $1
  and deleted_at is null;
