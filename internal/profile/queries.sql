-- name: GetProfile :one
-- One active member's profile numbers, from one snapshot. user_xp has a row
-- for every active user (0 when they have no events). books_rated counts every
-- rating row: one per book, never deleted, served by ratings_user_id_idx.
-- books_attended counts the member's attendances: at most one per proposal,
-- so one per book the club read, served by attendances_user_id_idx. A
-- removed member returns no row.
select u.id,
       u.display_name,
       x.total_xp::bigint as total_xp,
       (select count(*)
        from attendances a
        where a.user_id = u.id)::bigint as books_attended,
       (select count(*)
        from ratings r
        where r.user_id = u.id)::bigint as books_rated
from users u
join user_xp x on x.user_id = u.id
where u.id = $1
  and u.deleted_at is null;
