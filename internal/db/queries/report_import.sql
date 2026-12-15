-- name: LockReportImport :exec
select pg_advisory_xact_lock(1380996180, 1);

-- name: LockCronForReportImport :one
select * from crons where name = $1 for share;

-- name: LockChatForReportImport :one
select * from chats where chat_id = $1 and ch_type = $2 for share;

-- name: LockRecipientForReportImport :one
select id from recipients where name = $1 for share;

-- name: GetRecipientForReportImport :one
select r.type, c.public_id as chat_public_id, r.thread_id, r.need_delete_after_end_of_day,
       r.remote_path, e.dest, e.copy, e.subject, e.body,
       coalesce(nullif(r.config, 'null'::jsonb), '{}'::jsonb) = sqlc.arg(config)::jsonb as config_matches
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where r.id = sqlc.arg(id);
