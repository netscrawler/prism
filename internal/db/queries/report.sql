-- name: GetReportRowByID :one
select * from reports where id = $1 and not archived;

-- name: ListReportRows :many
select * from reports where not archived order by name;

-- name: GetAnyReportRowByName :one
select * from reports where name = $1 and not archived;

-- name: ListReportsForLK :many
select id, name, revision, coalesce(report_dsl_for_queries(dsl)->>'title', '')::text as title,
       coalesce((report_dsl_for_queries(dsl)->>'uses_period')::boolean, true)::boolean as uses_period
from reports
where not archived and (sqlc.arg('privileged')::boolean or
    report_visible_to(id, active, archived, all_access, sqlc.arg('account_id')::uuid))
order by name limit sqlc.arg('limit') offset sqlc.arg('offset')::bigint;

-- name: CountReportsForLK :one
select count(*) from reports
where not archived and (sqlc.arg('privileged')::boolean or
    report_visible_to(id, active, archived, all_access, sqlc.arg('account_id')::uuid));

-- name: GetBotReportForPeriod :one
select revision, dsl from reports
where id = sqlc.arg('id')::uuid and not archived
  and (active or sqlc.arg('test')::boolean)
  and (sqlc.arg('privileged')::boolean or
       report_visible_to(id, active, archived, all_access, sqlc.arg('account_id')::uuid));

-- name: CreateReportDSL :one
insert into reports (id, name, dsl, active, updated_by_id, updated_by_login)
values ($1, $2, $3, $4, sqlc.arg(updated_by_id), coalesce(sqlc.narg(updated_by_login)::text, 'ctl'))
on conflict (name) do nothing returning id;

-- name: GetReportRowByPublicLink :one
select r.* from public_reports p
join reports r on r.id = p.report_id
where p.public_id = $1 and not r.archived and p.revoked_at is null
  and (p.expires_at is null or p.expires_at > now());

-- name: PublicLinkExists :one
select exists (select 1 from public_reports where public_id = $1);

-- name: CreatePublicLink :one
insert into public_reports (public_id, report_id, expires_at)
select sqlc.arg(public_id)::uuid, id, sqlc.narg(expires_at)::timestamptz
from reports where name = sqlc.arg(report_name) and not archived
for share
returning public_id;

-- name: ListPublicLinks :many
select p.public_id, r.name as report_name, p.created_at, p.expires_at
from public_reports p
join reports r on r.id = p.report_id
where not r.archived and (sqlc.narg('report_name')::text is null or r.name = sqlc.narg('report_name'))
order by p.created_at desc;

-- name: ExpirePublicLink :execrows
update public_reports set expires_at = now()
where public_id = $1 and report_id is not null and revoked_at is null
  and (expires_at is null or expires_at > now());

-- name: RevokeReportPublicLinks :exec
update public_reports set revoked_at = now(), expires_at = least(expires_at, now())
where report_id = $1 and revoked_at is null;

-- name: ListRecipientsByReportID :many
select
    rc.id as recipient_id,
    rc.chat_id as chat_entity_id,
    rc.name,
    rc.config,
    rc.remote_path,
    rc.thread_id,
    rc.email_id,
    rc.type,
    rc.need_delete_after_end_of_day,
    e.dest,
    e.copy,
    e.subject,
    e.body,
    c.chat_id,
    c.title as chat_title,
    c.type as chat_type,
    c.description as chat_description,
    c.is_active as chat_is_active,
    c.ch_type as chat_ch_type
from report_recipients rr
join recipients rc on rc.id = rr.recipient_id
left join chats c on c.id = rc.chat_id
left join email_templates e on e.id = rc.email_id
where rr.report_id = $1;

-- name: LockRunRecipientsAndChats :many
select coalesce(c.id, 0)::int as chat_id
from (
    select rc.id, rc.chat_id
    from report_recipients rr
    join recipients rc on rc.id = rr.recipient_id
    where rr.report_id = $1
    order by rc.id for share of rc
) rc
left join lateral (select id from chats where id = rc.chat_id for share) c on true
order by rc.id;

-- name: ListCronsByReportID :many
select c.cron, c.name, c.description, c.is_active, c.event_type
from report_crons rc
join crons c on c.id = rc.cron_id
where rc.report_id = $1;

-- name: ListReportLinkedCrons :many
select c.cron as cron, c.name as name
from report_crons rc
left join crons c on c.id = rc.cron_id
left join reports r on rc.report_id = r.id
where c.is_active = true and r.name = $1 and not r.archived;

-- name: FindRecipientIDByName :one
select id from recipients where name = $1;

-- name: CreateRecipient :one
insert into recipients(name, config, remote_path, chat_id, thread_id, email_id, type, need_delete_after_end_of_day, public_id)
values ($1, coalesce(sqlc.narg(config)::jsonb, '{}'::jsonb), sqlc.narg(remote_path), sqlc.narg(chat_id), sqlc.narg(thread_id), sqlc.narg(email_id), sqlc.narg(type), sqlc.narg(need_delete_after_end_of_day), sqlc.arg(public_id))
returning id;

-- name: CreateEmailTemplate :one
insert into email_templates(dest, copy, subject, body) values ($1, $2, $3, $4) returning id;

-- name: LinkRecipientToReport :exec
insert into report_recipients(report_id, recipient_id) values ($1, $2);

-- name: FindCronIDByName :one
select id from crons where name = $1;

-- name: CreateCron :one
insert into crons(cron, name, description, is_active, event_type, public_id) values ($1, $2, $3, $4, $5, $6) returning id;

-- name: LinkCronToReport :exec
insert into report_crons(report_id, cron_id) values ($1, $2);

-- name: ListConnectionUsageReports :many
select id, name, dsl, archived from reports order by name;
