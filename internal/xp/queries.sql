-- name: InsertAward :execrows
-- Affects no row when xp_events_one_award_per_source already holds this award,
-- so a repeat never pays twice.
insert into xp_events (user_id, rule_key, source_type, source_id, points)
values (sqlc.arg(user_id), sqlc.arg(rule_key), sqlc.arg(source_type), sqlc.arg(source_id), sqlc.arg(points))
on conflict (user_id, rule_key, source_type, source_id) where reverses_event_id is null do nothing;
