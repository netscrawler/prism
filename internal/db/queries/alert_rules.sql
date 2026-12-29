-- name: LockAlertReport :one
select id, coalesce(report_dsl_for_queries(dsl)->>'title', '')::text as title
from reports
where id = sqlc.narg(report_id)::uuid
   or (sqlc.narg(report_id)::uuid is null and name = sqlc.arg(report_name))
for no key update;

-- name: GetAlertPreviousOutcome :one
select outcome from report_last_outcome where report_id = $1;

-- name: SaveAlertOutcome :exec
insert into report_last_outcome (report_id, outcome)
values ($1, $2)
on conflict (report_id) do update set outcome = excluded.outcome;

-- name: ListMatchingAlertRules :many
select (delivery_manager(ar.id, da.owner_id)
        and exists(select from accounts u where u.id=da.owner_id and not u.must_change_password
            and (u.source='local' or u.ad_checked_at >= now()-interval '24 hours')
            and (ar.scope_kind <> 'all' or u.role='admin'))
        and case when ar.scope_kind='datasets'
            then coalesce(dataset_permission(sqlc.arg(object_id)::uuid,da.owner_id),'use') in ('view','edit','manage')
            else alert_scope_visible('reports',array[sqlc.arg(object_id)::uuid],da.owner_id) end
        and (delivery_permissions(rc.public_id,da.owner_id)&2)<>0)::boolean as allowed,
       ar.id, ar.cooldown_minutes, rc.type, rc.thread_id, rc.email_id,
       e.dest, e.copy, c.chat_id, c.ch_type
from alert_rules ar
join delivery_access da on da.id=ar.id
join recipients rc on rc.id = ar.recipient_id
left join chats c on c.id = rc.chat_id
left join email_templates e on e.id = rc.email_id
where ar.enabled and sqlc.arg(event)::text = any (ar.events)
  and (ar.scope_kind='datasets') = sqlc.arg(is_dataset)::boolean
  and (
    ar.scope_kind = 'all'
    or (ar.scope_kind in ('reports','datasets') and sqlc.arg(object_id)::uuid = any (ar.scope_ids))
    or (ar.scope_kind = 'groups' and exists (
        select 1 from report_alert_groups rg
        where rg.report_id = sqlc.arg(object_id)::uuid and rg.group_id = any (ar.scope_ids)
    ))
  )
for key share of ar;

-- name: ReserveAlertCooldown :execrows
insert into alert_state (rule_id, report_id, event, last_sent_at)
values ($1, $2, $3, $4)
on conflict (rule_id, report_id, event) do update set last_sent_at = excluded.last_sent_at
where alert_state.last_sent_at <= excluded.last_sent_at - make_interval(mins => sqlc.arg(cooldown_minutes)::int);

-- name: ReserveDatasetAlertCooldown :execrows
insert into dataset_alert_state (rule_id, dataset_id, event, last_sent_at)
values ($1, $2, $3, $4)
on conflict (rule_id, dataset_id, event) do update set last_sent_at = excluded.last_sent_at
where dataset_alert_state.last_sent_at <= excluded.last_sent_at - make_interval(mins => sqlc.arg(cooldown_minutes)::int);

-- name: ListAlertRules :many
select sqlc.embed(ar), case when (delivery_permissions(rc.public_id,sqlc.arg(actor)::uuid)&3)<>0 then rc.public_id end::uuid as recipient_public_id,
       delivery_permissions(ar.id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(ar.id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       (da.owner_id is null)::boolean as owner_missing
from alert_rules ar join delivery_access da on da.id=ar.id
join recipients rc on rc.id = ar.recipient_id
where strpos(lower(ar.name), lower(sqlc.arg('q')::text)) > 0
  and (sqlc.narg('enabled')::boolean is null or ar.enabled = sqlc.narg('enabled')::boolean)
  and (delivery_permissions(ar.id,sqlc.arg(actor)::uuid)&1)<>0 and delivery_scope_visible(ar.scope_kind,ar.scope_ids,sqlc.arg(actor)::uuid)
order by ar.name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountAlertRules :one
select count(*)
from alert_rules
where strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
  and (sqlc.narg('enabled')::boolean is null or enabled = sqlc.narg('enabled')::boolean)
  and (delivery_permissions(id,sqlc.arg(actor)::uuid)&1)<>0 and delivery_scope_visible(scope_kind,scope_ids,sqlc.arg(actor)::uuid);

-- name: GetAlertRule :one
select sqlc.embed(ar), case when (delivery_permissions(rc.public_id,sqlc.arg(actor)::uuid)&3)<>0 then rc.public_id end::uuid as recipient_public_id,
       delivery_permissions(ar.id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(ar.id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       (da.owner_id is null)::boolean as owner_missing
from alert_rules ar join delivery_access da on da.id=ar.id
join recipients rc on rc.id = ar.recipient_id
where ar.id = sqlc.arg(id) and (delivery_permissions(ar.id,sqlc.arg(actor)::uuid)&1)<>0 and delivery_scope_visible(ar.scope_kind,ar.scope_ids,sqlc.arg(actor)::uuid);

-- name: LockAlertRule :one
select sqlc.embed(ar), rc.public_id as recipient_public_id
from alert_rules ar
join recipients rc on rc.id = ar.recipient_id
join delivery_access da on da.id=ar.id
where ar.id = $1
for update of ar,da;

-- name: CreateAlertRule :one
insert into alert_rules (id, name, enabled, scope_kind, scope_ids, events, recipient_id, cooldown_minutes, panel, cron_id)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
returning revision;

-- name: UpdateAlertRule :one
update alert_rules
set name = $2, enabled = $3, scope_kind = $4, scope_ids = $5, events = $6,
    recipient_id = $7, cooldown_minutes = $8, panel = $9, cron_id = $10, revision = revision + 1
where id = $1
returning revision;

-- name: DeleteAlertRule :exec
delete from alert_rules where id = $1;

-- name: FindAlertRecipient :one
select id, type from recipients where public_id = $1;

-- name: LockAlertScopeReports :many
select id from reports where id = any($1::uuid[]) order by id for share;

-- name: LockAlertScopeDatasets :many
select id from datasets where id = any($1::uuid[]) order by id for share;

-- name: AlertScopeVisible :one
select delivery_scope_visible(sqlc.arg(kind)::text,sqlc.arg(ids)::uuid[],sqlc.arg(actor)::uuid)::boolean;

-- name: LockAlertPanel :one
select d.id from dashboards d
where d.id=sqlc.arg(dashboard_id) and dashboard_permission(d.id,sqlc.arg(actor)::uuid) is not null
and exists(
    select from json_array_elements((select definition->'panels' from dashboard_publications
        where dashboard_id=d.id order by version desc limit 1)) p
    where p->>'id'=sqlc.arg(panel_id)::text and p->'source' is not null
)
for share;

-- name: LockAlertCron :one
select c.public_id from crons c join delivery_access a on a.id=c.public_id
where c.public_id=sqlc.arg(cron_id) and c.event_type=0 and c.is_active
and (delivery_permissions(c.public_id,sqlc.arg(actor)::uuid)&2)<>0
for share of c,a;
