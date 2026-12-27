-- name: LockReportRecipient :one
select id, type, chat_id, email_id, remote_path, public_id from recipients where name = $1 for share;

-- name: LockReportChatChannel :one
select ch_type from chats where id = $1 for share;

-- name: LockReportEmailTemplate :one
select dest from email_templates where id = $1 for share;

-- name: LockReportCron :one
select id, cron, public_id from crons where event_type = 0 and name = $1 for share;

-- name: LockReportSecret :one
select s.id, s.host, coalesce(c.properties->>'base_url','')::text as base_url
from secrets s left join connections c on c.kind='http' and c.name=sqlc.arg(connection_name)
    and (source_permissions(c.id,sqlc.arg(actor)::uuid) & 2) <> 0
where s.name=sqlc.arg(name) for share of s;

-- name: LockReportScript :one
select s.id from lua_scripts s join script_access a on a.script_id=s.id
where s.name = $1 for share of s,a;

-- name: GetReportScriptForUse :one
-- Отдельный снимок после блокировки учитывает завершившийся параллельный отзыв прав.
select script from lua_scripts
where id=sqlc.arg(id) and (script_permissions(id,sqlc.arg(actor)::uuid) & 2) <> 0;
