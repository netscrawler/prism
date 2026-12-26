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
select ar.id, ar.cooldown_minutes, rc.type, rc.thread_id, rc.email_id,
       e.dest, e.copy, c.chat_id, c.ch_type
from alert_rules ar
join recipients rc on rc.id = ar.recipient_id
left join chats c on c.id = rc.chat_id
left join email_templates e on e.id = rc.email_id
where ar.enabled and sqlc.arg(event)::text = any (ar.events)
  and (
    ar.scope_kind = 'all'
    or (ar.scope_kind = 'reports' and sqlc.arg(report_id)::uuid = any (ar.scope_ids))
    or (ar.scope_kind = 'groups' and exists (
        select 1 from report_alert_groups rg
        where rg.report_id = sqlc.arg(report_id)::uuid and rg.group_id = any (ar.scope_ids)
    ))
  )
for key share of ar;

-- name: ReserveAlertCooldown :execrows
insert into alert_state (rule_id, report_id, event, last_sent_at)
values ($1, $2, $3, $4)
on conflict (rule_id, report_id, event) do update set last_sent_at = excluded.last_sent_at
where alert_state.last_sent_at <= excluded.last_sent_at - make_interval(mins => sqlc.arg(cooldown_minutes)::int);

-- name: ListAlertRules :many
select sqlc.embed(ar), rc.public_id as recipient_public_id
from alert_rules ar
join recipients rc on rc.id = ar.recipient_id
where strpos(lower(ar.name), lower(sqlc.arg('q')::text)) > 0
  and (sqlc.narg('enabled')::boolean is null or ar.enabled = sqlc.narg('enabled')::boolean)
  and alert_scope_visible(ar.scope_kind,ar.scope_ids,sqlc.arg(actor)::uuid)
order by ar.name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountAlertRules :one
select count(*)
from alert_rules
where strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
  and (sqlc.narg('enabled')::boolean is null or enabled = sqlc.narg('enabled')::boolean)
  and alert_scope_visible(scope_kind,scope_ids,sqlc.arg(actor)::uuid);

-- name: GetAlertRule :one
select sqlc.embed(ar), rc.public_id as recipient_public_id
from alert_rules ar
join recipients rc on rc.id = ar.recipient_id
where ar.id = sqlc.arg(id) and alert_scope_visible(ar.scope_kind,ar.scope_ids,sqlc.arg(actor)::uuid);

-- name: LockAlertRule :one
select sqlc.embed(ar), rc.public_id as recipient_public_id
from alert_rules ar
join recipients rc on rc.id = ar.recipient_id
where ar.id = $1
for no key update of ar;

-- name: CreateAlertRule :one
insert into alert_rules (id, name, enabled, scope_kind, scope_ids, events, recipient_id, cooldown_minutes)
values ($1, $2, $3, $4, $5, $6, $7, $8)
returning revision;

-- name: UpdateAlertRule :one
update alert_rules
set name = $2, enabled = $3, scope_kind = $4, scope_ids = $5, events = $6,
    recipient_id = $7, cooldown_minutes = $8, revision = revision + 1
where id = $1
returning revision;

-- name: DeleteAlertRule :exec
delete from alert_rules where id = $1;

-- name: FindAlertRecipient :one
select id, type from recipients where public_id = $1;

-- name: LockAlertScopeReports :many
select id from reports where id = any($1::uuid[]) order by id for share;

-- name: AlertReportsVisible :one
select alert_scope_visible('reports',sqlc.arg(ids)::uuid[],sqlc.arg(actor)::uuid)::boolean;
