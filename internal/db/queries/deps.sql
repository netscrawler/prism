-- name: ListRecipientsUsingChat :many
select id, public_id, name, type
from recipients
where chat_id = $1
order by id;

-- name: ListReportsUsingChat :many
select distinct r.id, r.name, r.archived
from reports r
join report_recipients rr on rr.report_id = r.id
join recipients rc on rc.id = rr.recipient_id
where rc.chat_id = $1
order by r.name;

-- name: ListReportsUsingRecipient :many
select r.id, r.name, r.archived
from reports r
join report_recipients rr on rr.report_id = r.id
where rr.recipient_id = $1
order by r.name;

-- name: ListAlertRulesUsingRecipient :many
select id
from alert_rules
where recipient_id = $1
order by id;

-- name: ListReportsUsingCron :many
select r.id, r.name, r.archived
from reports r
join report_crons rc on rc.report_id = r.id
where rc.cron_id = $1
order by r.name;

-- name: ListRunsUsingDeliveryResource :many
select id from runs
where state in ('queued', 'running')
  and case sqlc.arg(kind)::text
    when 'recipient' then snapshot->'recipient_ids' @> jsonb_build_array(sqlc.arg(resource_id)::int)
    when 'chat' then snapshot->'chat_ids' @> jsonb_build_array(sqlc.arg(resource_id)::int)
    when 'cron' then cron_id = sqlc.arg(resource_id)::int
    else false
  end
order by id;

-- name: ListRunsUsingConnection :many
select id from runs
where state in ('queued', 'running')
  and snapshot->'connections' @> jsonb_build_array(case when sqlc.arg(config_mode)::boolean
    then jsonb_build_object('kind', sqlc.arg(connection_kind)::text,
        'name', sqlc.arg(connection_name)::text, 'id', sqlc.arg(connection_id)::uuid)
    else jsonb_build_object('id', sqlc.arg(connection_id)::uuid)
  end)
order by id;

-- name: ListRunsUsingSecrets :many
select runs.id, dependency.name::text as name
from runs
cross join lateral jsonb_object_keys(case when jsonb_typeof(runs.snapshot->'secrets') = 'object'
    then runs.snapshot->'secrets' end) as dependency(name)
where runs.state in ('queued', 'running')
  and dependency.name = any(sqlc.arg(secret_names)::text[])
order by runs.id;

-- name: ListRunsUsingScript :many
select id from runs
where state in ('queued', 'running')
  and snapshot->'scripts'->sqlc.arg(script_name)::text is not null
order by id;
