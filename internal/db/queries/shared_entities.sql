-- name: GetLKRecipient :one
select r.id, r.public_id, r.revision, r.name, r.type, c.public_id as chat_public_id, r.thread_id,
       r.need_delete_after_end_of_day, r.remote_path, r.email_id, e.dest, e.copy, e.subject, e.body
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where r.public_id = $1;

-- name: ListLKRecipients :many
select r.id, r.public_id, r.revision, r.name, r.type, c.public_id as chat_public_id, r.thread_id,
       r.need_delete_after_end_of_day, r.remote_path, r.email_id, e.dest, e.copy, e.subject, e.body
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
order by r.name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountLKRecipients :one
select count(*) from recipients where strpos(lower(name), lower($1::text)) > 0;

-- name: LockLKRecipient :one
select revision from recipients where public_id = $1 for update;

-- name: UpdateLKRecipient :exec
update recipients
set type = sqlc.arg('type'), chat_id = sqlc.arg('chat_id'), thread_id = sqlc.arg('thread_id'),
    need_delete_after_end_of_day = sqlc.arg('need_delete_after_end_of_day'), remote_path = sqlc.arg('remote_path'),
    email_id = sqlc.arg('email_id'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteLKRecipient :exec
delete from recipients where public_id = $1;

-- name: LockEmailTemplate :one
select id from email_templates where id = $1 for update;

-- name: DeleteUnusedEmailTemplate :exec
delete from email_templates e
where e.id = $1 and not exists (select 1 from recipients where email_id = e.id);

-- name: GetLKChat :one
select * from chats where public_id = $1;

-- name: ListLKChats :many
select * from chats
where sqlc.arg('q')::text = '' or strpos(chat_id::text, sqlc.arg('q')::text) > 0
      or strpos(lower(title), lower(sqlc.arg('q')::text)) > 0
order by chat_id, ch_type
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountLKChats :one
select count(*) from chats
where $1::text = '' or strpos(chat_id::text, $1::text) > 0
      or strpos(lower(title), lower($1::text)) > 0;

-- name: LockLKChat :one
select revision from chats where public_id = $1 for update;

-- name: FindChatForLKRecipient :one
select id, ch_type from chats where public_id = $1 for key share;

-- name: UpdateLKChat :exec
update chats
set type = sqlc.arg('type'), title = sqlc.arg('title'), description = sqlc.arg('description'),
    is_active = sqlc.arg('is_active'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteLKChat :exec
delete from chats where public_id = $1;

-- name: GetLKCron :one
select * from crons where public_id = $1;

-- name: ListLKCrons :many
select * from crons
where strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
order by name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountLKCrons :one
select count(*) from crons where strpos(lower(name), lower($1::text)) > 0;

-- name: LockLKCron :one
select revision from crons where public_id = $1 for update;

-- name: UpdateLKCron :exec
update crons
set cron = sqlc.arg('cron'), description = sqlc.arg('description'), is_active = sqlc.arg('is_active'),
    event_type = sqlc.arg('event_type'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteLKCron :exec
delete from crons where public_id = $1;
