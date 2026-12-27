-- name: ListRecipientsUsingChat :many
select id, public_id, name, type, (delivery_permissions(public_id,sqlc.arg(actor)::uuid) & 1 <> 0)::boolean as visible
from recipients
where chat_id = sqlc.arg(chat_id)
order by id;

-- name: ListReportsUsingChat :many
select distinct r.id, r.name, r.archived, (report_permissions(r.id,sqlc.arg(actor)::uuid) & 5 = 5)::boolean as visible
from reports r
join report_recipients rr on rr.report_id = r.id
join recipients rc on rc.id = rr.recipient_id
where rc.chat_id = sqlc.arg(chat_id)
order by r.name;

-- name: ListReportsUsingRecipient :many
select r.id, r.name, r.archived, (report_permissions(r.id,sqlc.arg(actor)::uuid) & 5 = 5)::boolean as visible
from reports r
join report_recipients rr on rr.report_id = r.id
where rr.recipient_id = sqlc.arg(recipient_id)
order by r.name;

-- name: ListAlertRulesUsingRecipient :many
select id, name, enabled, (delivery_permissions(id,sqlc.arg(actor)::uuid) & 1 <> 0
            and delivery_scope_visible(scope_kind,scope_ids,sqlc.arg(actor)::uuid))::boolean as visible
from alert_rules
where recipient_id = sqlc.arg(recipient_id)
order by id;

-- name: ListReportsUsingCron :many
select r.id, r.name, r.archived, (report_permissions(r.id,sqlc.arg(actor)::uuid) & 5 = 5)::boolean as visible
from reports r
join report_crons rc on rc.report_id = r.id
where rc.cron_id = sqlc.arg(cron_id)
order by r.name;

-- name: ListRunsUsingDeliveryResource :many
select id, journal_run_visible(report_id,author_id,kind,sqlc.arg(actor)::uuid,true)::boolean as visible from runs
where state in ('queued', 'running')
  and case sqlc.arg(kind)::text
    when 'recipient' then snapshot->'recipient_ids' @> jsonb_build_array(sqlc.arg(resource_id)::int)
    when 'chat' then snapshot->'chat_ids' @> jsonb_build_array(sqlc.arg(resource_id)::int)
    when 'cron' then cron_id = sqlc.arg(resource_id)::int
    else false
  end
order by id;

-- name: ListRunsUsingConnection :many
select id, journal_run_visible(report_id,author_id,kind,sqlc.arg(actor)::uuid,true)::boolean as visible
from runs
where state in ('queued', 'running')
  and snapshot->'connections' @> jsonb_build_array(jsonb_build_object('id', sqlc.arg(connection_id)::uuid))
order by id;

-- name: ListRunsUsingSecrets :many
select runs.id, dependency.name::text as name,
       journal_run_visible(report_id,author_id,kind,sqlc.arg(actor)::uuid,true)::boolean as visible
from runs
cross join lateral jsonb_object_keys(case when jsonb_typeof(runs.snapshot->'secrets') = 'object'
    then runs.snapshot->'secrets' end) as dependency(name)
where runs.state in ('queued', 'running')
  and dependency.name = any(sqlc.arg(secret_names)::text[])
order by runs.id;

-- name: ListRunsUsingScript :many
select id, journal_run_visible(report_id,author_id,kind,sqlc.arg(account_id)::uuid,true)::boolean as visible
from runs
where state in ('queued', 'running')
  and snapshot->'scripts'->sqlc.arg(script_name)::text is not null
order by id;
