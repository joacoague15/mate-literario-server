-- name: InsertAward :execrows
-- Affects no row when xp_events_one_award_per_source already holds this award,
-- so a repeat never pays twice.
insert into xp_events (user_id, rule_key, source_type, source_id, points)
values (sqlc.arg(user_id), sqlc.arg(rule_key), sqlc.arg(source_type), sqlc.arg(source_id), sqlc.arg(points))
on conflict (user_id, rule_key, source_type, source_id) where reverses_event_id is null do nothing;

-- name: InsertReversal :execrows
-- Writes the row that cancels an award: the same user, rule and source, the
-- award's points negated, pointing at the award. Affects no row when there is
-- no such award or it is already reversed (reverses_event_id is unique).
insert into xp_events (user_id, rule_key, source_type, source_id, points, reverses_event_id)
select e.user_id, e.rule_key, e.source_type, e.source_id, -e.points, e.id
from xp_events e
where e.user_id = sqlc.arg(user_id)
  and e.rule_key = sqlc.arg(rule_key)
  and e.source_type = sqlc.arg(source_type)
  and e.source_id = sqlc.arg(source_id)
  and e.reverses_event_id is null
on conflict (reverses_event_id) do nothing;
