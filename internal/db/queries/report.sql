-- name: GetReportRowByID :one
select * from reports where id = $1 and not archived;

-- name: GetAnyReportRowByName :one
select * from reports where name = $1 and not archived;

-- name: GetBotReport :one
select sqlc.embed(r), (report_permissions(r.id,sqlc.arg(account_id)::uuid) & 5 = 5)::boolean as full_access
from reports r
where r.id=sqlc.arg(id) and not r.archived
  and (r.active or (report_permissions(r.id,sqlc.arg(account_id)::uuid) & 5)=5)
  and (report_permissions(r.id,sqlc.arg(account_id)::uuid) & 2)<>0;

-- name: ListBotReports :many
select id, name, revision, coalesce(report_dsl_for_queries(dsl)->>'title', '')::text as title,
       coalesce((report_dsl_for_queries(dsl)->>'uses_period')::boolean, true)::boolean as uses_period
from reports
where not archived and (active or (sqlc.arg('privileged')::boolean and (report_permissions(id,sqlc.arg('account_id')::uuid) & 5)=5))
  and (report_permissions(id,sqlc.arg('account_id')::uuid) & 2)<>0
order by name limit sqlc.arg('limit') offset sqlc.arg('offset')::bigint;

-- name: CountBotReports :one
select count(*) from reports
where not archived and (active or (sqlc.arg('privileged')::boolean and (report_permissions(id,sqlc.arg('account_id')::uuid) & 5)=5))
  and (report_permissions(id,sqlc.arg('account_id')::uuid) & 2)<>0;

-- name: GetBotReportForPeriod :one
select revision, dsl from reports
where id = sqlc.arg('id')::uuid and not archived
  and (active or (sqlc.arg('test')::boolean and sqlc.arg('privileged')::boolean
       and (report_permissions(id,sqlc.arg('account_id')::uuid) & 5)=5))
  and (report_permissions(id,sqlc.arg('account_id')::uuid) & 2)<>0;

-- name: CreateReportDSL :one
insert into reports (id, name, dsl, active, creator_id, owner_id, updated_by_id, updated_by_login)
values ($1, $2, $3, $4, sqlc.arg(updated_by_id), sqlc.arg(updated_by_id), sqlc.arg(updated_by_id), coalesce(sqlc.narg(updated_by_login)::text, 'ctl'))
on conflict (name) do nothing returning id;

-- name: LockPublicLinkReport :one
select id, active, archived, dsl from reports
where id = $1 for share;

-- name: RevokeReportPublicLinks :exec
update public_links set revoked_at = now(), revoke_reason = 'report_archived'
where report_id = $1 and revoked_at is null;

-- name: RevokeAccountPublicLinks :execrows
update public_links set revoked_at = now(), revoke_reason = 'author_access_revoked'
where author_id = $1 and revoked_at is null;

-- name: InsertManagedPublicLink :exec
insert into public_links (id, report_id, token_hash, author_id, author_login, expires_at, outputs)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: ListManagedPublicLinks :many
select p.id, p.author_id, p.author_login, p.created_at, p.expires_at, p.revoked_at,
       (case
           when p.revoked_at is not null then 'revoked'
           when p.expires_at <= now() then 'expired'
           when r.id is null or r.archived then 'inactive'
           else 'active'
       end)::text as status
from public_links p left join reports r on r.id = p.report_id
where p.report_id = sqlc.arg(report_id)::uuid and report_manager(r.id,sqlc.arg(actor)::uuid)
order by p.created_at desc, p.id;

-- name: LockManagedPublicLink :one
select p.revoked_at, r.id as report_id from public_links p
join reports r on r.id = p.report_id
where p.id = $1 for update of r, p;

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
    c.ch_type as chat_ch_type,
    (sqlc.narg(bot_actor)::uuid is not null and (delivery_permissions(rc.public_id,sqlc.narg(bot_actor)::uuid)&1)=0)::boolean as hide_recipient,
    (sqlc.narg(bot_actor)::uuid is not null and (delivery_permissions(c.public_id,sqlc.narg(bot_actor)::uuid)&1)=0)::boolean as hide_chat
from report_recipients rr
join recipients rc on rc.id = rr.recipient_id
left join chats c on c.id = rc.chat_id
left join email_templates e on e.id = rc.email_id
where rr.report_id = sqlc.arg(report_id);

-- name: LockRunRecipientsAndChats :many
select coalesce(c.id, 0)::int as chat_id
from (
    select rc.id, rc.chat_id, rc.email_id
    from report_recipients rr
    join recipients rc on rc.id = rr.recipient_id
    where rr.report_id = $1
    order by rc.id for share of rc, rr
) rc
left join lateral (select id from chats where id = rc.chat_id for share) c on true
left join lateral (select id from email_templates where id = rc.email_id for share) e on true
order by rc.id;

-- name: ListReportLinkedCrons :many
select c.cron as cron, c.name as name,
       ((delivery_permissions(c.public_id,sqlc.arg(actor)::uuid)&1)<>0)::boolean as visible
from report_crons rc
left join crons c on c.id = rc.cron_id
left join reports r on rc.report_id = r.id
where c.event_type = 0 and c.is_active = true and r.name = sqlc.arg(name) and not r.archived
  and (report_permissions(r.id,sqlc.arg(actor)::uuid)&7)=7;
