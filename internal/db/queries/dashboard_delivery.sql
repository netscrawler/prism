-- name: GetDashboardDelivery :one
select cron_id, recipient_id, snapshot from dashboard_deliveries
where dashboard_id=$1 and account_id=$2;

-- name: SetDashboardDelivery :exec
insert into dashboard_deliveries(dashboard_id,account_id,cron_id,recipient_id,snapshot,revision)
values ($1,$2,$3,$4,$5,$6)
on conflict (dashboard_id,account_id) do update
set cron_id=excluded.cron_id, recipient_id=excluded.recipient_id,
    snapshot=excluded.snapshot, revision=excluded.revision, created_at=excluded.created_at;

-- name: DeleteDashboardDelivery :exec
delete from dashboard_deliveries where dashboard_id=$1 and account_id=$2;

-- name: ListDashboardDeliveries :many
select d.dashboard_id, d.account_id, d.cron_id, d.recipient_id, d.snapshot, d.revision, c.cron as expression
from dashboard_deliveries d join crons c on c.public_id=d.cron_id
where c.event_type=0 and c.is_active;

-- name: ClaimDashboardDelivery :execrows
update dashboard_deliveries set last_tick=sqlc.arg(tick)::timestamptz
where revision=sqlc.arg(revision) and created_at<=sqlc.arg(tick)
  and (last_tick is null or last_tick<sqlc.arg(tick));

-- name: CheckDashboardDelivery :one
select exists(select from dashboard_deliveries d join crons c on c.public_id=d.cron_id
    where d.revision=sqlc.arg(revision) and c.is_active and c.event_type=0 and c.cron=sqlc.arg(expression));

-- name: DashboardDeliveryTarget :one
select r.name, r.type, r.thread_id, r.remote_path, r.need_delete_after_end_of_day,
       c.chat_id, c.ch_type, e.dest, e.copy, e.subject, e.body
from recipients r
join crons s on s.public_id=sqlc.arg(cron_id) and s.event_type=0 and s.is_active
left join chats c on c.id=r.chat_id
left join email_templates e on e.id=r.email_id
where r.public_id=sqlc.arg(recipient_id)
    and (delivery_permissions(s.public_id,sqlc.arg(actor)::uuid)&2)<>0
    and (delivery_permissions(r.public_id,sqlc.arg(actor)::uuid)&2)<>0
    and (sqlc.arg(panel_alert)::boolean or r.chat_id is null or (delivery_permissions(c.public_id,sqlc.arg(actor)::uuid)&2)<>0);

-- name: DashboardDeliveryUses :one
select exists(select from dashboard_deliveries d where d.cron_id=sqlc.arg(resource_id) or d.recipient_id=sqlc.arg(resource_id)
    union all select from alert_rules r where r.cron_id=sqlc.arg(resource_id));

-- name: ClearDashboardDeliveries :exec
delete from dashboard_deliveries where dashboard_id=$1;
