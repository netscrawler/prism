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

-- name: LockPublicLinkReport :one
select id, active, archived, dsl from reports
where id = sqlc.narg(report_id)::uuid or (name = sqlc.narg(report_name)::text and not archived)
for share;

-- name: RevokeReportPublicLinks :exec
update public_links set revoked_at = now(), revoke_reason = 'report_archived'
where report_id = $1 and revoked_at is null;

-- name: RevokeAccountPublicLinks :execrows
update public_links set revoked_at = now(), revoke_reason = 'author_access_revoked'
where author_id = $1 and revoked_at is null;

-- name: InsertManagedPublicLink :exec
insert into public_links (id, report_id, token_hash, author_id, author_login, expires_at)
values ($1, $2, $3, $4, $5, $6);

-- name: ListManagedPublicLinks :many
select p.id, p.author_id, p.author_login, p.created_at, p.expires_at, p.revoked_at,
       coalesce(r.name, p.report_id::text)::text as report_name,
       (case
           when p.revoked_at is not null then 'revoked'
           when p.expires_at <= now() then 'expired'
           when r.id is null or not r.active or r.archived then 'inactive'
           else 'active'
       end)::text as status
from public_links p left join reports r on r.id = p.report_id
where (sqlc.narg(report_id)::uuid is null or p.report_id = sqlc.narg(report_id))
  and (sqlc.narg(report_name)::text is null or r.name = sqlc.narg(report_name))
order by p.created_at desc, p.id;

-- name: LockManagedPublicLink :one
select revoked_at from public_links where id = $1 for update;

-- name: RevokeManagedPublicLink :exec
update public_links set revoked_at = now(), revoke_reason = sqlc.arg(reason)::text
where id = sqlc.arg(id) and revoked_at is null;

-- name: GetPublicLinkByHash :one
select * from public_links where token_hash = $1;

-- name: LockPublicLinkForGeneration :one
select revoked_at, expires_at from public_links where id = $1 for update;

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
