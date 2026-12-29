-- name: ListPanelAlerts :many
select ar.id, ar.revision, ar.name, ar.scope_ids, ar.panel, ar.events, ar.cooldown_minutes,
       da.owner_id, c.cron as expression, r.public_id as recipient_id
from alert_rules ar
join delivery_access da on da.id=ar.id
join crons c on c.public_id=ar.cron_id
join recipients r on r.id=ar.recipient_id
where ar.scope_kind='panel' and ar.enabled and c.is_active and c.event_type=0
  and delivery_manager(ar.id,da.owner_id);

-- name: ClaimPanelAlert :one
insert into panel_alert_state(rule_id,revision,tick,state)
select ar.id, ar.revision, sqlc.arg(tick)::timestamptz, '{}'::jsonb from alert_rules ar
where ar.id=sqlc.arg(rule_id) and ar.revision=sqlc.arg(revision) and ar.scope_kind='panel' and ar.enabled
for share
on conflict (rule_id) do update
set revision=excluded.revision, tick=excluded.tick,
    state=case when panel_alert_state.revision=excluded.revision then panel_alert_state.state else '{}'::jsonb end
where panel_alert_state.tick < excluded.tick and panel_alert_state.revision <= excluded.revision
returning state;

-- name: SavePanelAlert :execrows
update panel_alert_state set state=$1 where rule_id=$2 and revision=$3 and tick=$4;

-- name: CheckPanelAlert :one
select exists(select from alert_rules ar
    join delivery_access da on da.id=ar.id
    join crons c on c.public_id=ar.cron_id
    join panel_alert_state s on s.rule_id=ar.id and s.revision=ar.revision
    where ar.id=sqlc.arg(id) and ar.revision=sqlc.arg(revision) and ar.enabled
      and da.owner_id=sqlc.arg(owner_id) and delivery_manager(ar.id,da.owner_id)
      and c.cron=sqlc.arg(expression) and c.is_active and c.event_type=0 and s.tick=sqlc.arg(tick));
