-- name: GetProfile :one
-- One active member's profile numbers, from one snapshot. user_xp has a row
-- for every active user (0 when they have no events). A removed member
-- returns no row.
select u.id,
       u.display_name,
       x.total_xp::bigint as total_xp,
       (select count(*)
        from attendances a
        where a.user_id = u.id)::bigint as meetings_attended
from users u
join user_xp x on x.user_id = u.id
where u.id = $1
  and u.deleted_at is null;
