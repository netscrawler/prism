-- name: CreateRecipient :one
insert into recipients(name, config, remote_path, chat_id, thread_id, email_id, type, need_delete_after_end_of_day, public_id)
values ($1, coalesce(sqlc.narg(config)::jsonb, '{}'::jsonb), sqlc.narg(remote_path), sqlc.narg(chat_id), sqlc.narg(thread_id), sqlc.narg(email_id), sqlc.narg(type), sqlc.narg(need_delete_after_end_of_day), sqlc.arg(public_id))
returning id;

-- name: GetRecipient :one
select r.id, r.public_id, r.revision, r.name, r.type, c.public_id as chat_public_id, r.thread_id,
       r.need_delete_after_end_of_day, r.remote_path, r.email_id, e.dest, e.copy, e.subject, e.body
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where r.public_id = $1;

-- name: ListRecipients :many
select r.id, r.public_id, r.revision, r.name, r.type, c.public_id as chat_public_id, r.thread_id,
       r.need_delete_after_end_of_day, r.remote_path, r.email_id, e.dest, e.copy, e.subject, e.body
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
order by r.name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountRecipients :one
select count(*) from recipients where strpos(lower(name), lower($1::text)) > 0;

-- name: LockRecipient :one
select revision from recipients where public_id = $1 for update;

-- name: UpdateRecipient :exec
update recipients
set type = sqlc.arg('type'), chat_id = sqlc.arg('chat_id'), thread_id = sqlc.arg('thread_id'),
    need_delete_after_end_of_day = sqlc.arg('need_delete_after_end_of_day'), remote_path = sqlc.arg('remote_path'),
    email_id = sqlc.arg('email_id'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteRecipient :exec
delete from recipients where public_id = $1;

-- name: CreateEmailTemplate :one
insert into email_templates(dest, copy, subject, body) values ($1, $2, $3, $4) returning id;

-- name: LockEmailTemplate :one
select id from email_templates where id = $1 for update;

-- name: DeleteUnusedEmailTemplate :exec
delete from email_templates e
where e.id = $1 and not exists (select 1 from recipients where email_id = e.id);

-- name: CreateChat :one
insert into chats(chat_id, title, type, description, is_active, ch_type, public_id)
values ($1, $2, $3, $4, $5, $6, $7)
returning id;

-- name: GetChat :one
select * from chats where public_id = $1;

-- name: ListManagedChats :many
select * from chats
where sqlc.arg('q')::text = '' or strpos(chat_id::text, sqlc.arg('q')::text) > 0
      or strpos(lower(title), lower(sqlc.arg('q')::text)) > 0
order by chat_id, ch_type
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountChats :one
select count(*) from chats
where $1::text = '' or strpos(chat_id::text, $1::text) > 0
      or strpos(lower(title), lower($1::text)) > 0;

-- name: LockChat :one
select revision from chats where public_id = $1 for update;

-- name: FindChatForRecipient :one
select id, ch_type from chats where public_id = $1 for key share;

-- name: UpdateChat :exec
update chats
set type = sqlc.arg('type'), title = sqlc.arg('title'), description = sqlc.arg('description'),
    is_active = sqlc.arg('is_active'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteManagedChat :exec
delete from chats where public_id = $1;

-- name: CreateCron :one
insert into crons(cron, name, description, is_active, event_type, public_id) values ($1, $2, $3, $4, $5, $6) returning id;

-- name: GetCron :one
select * from crons where public_id = $1;

-- name: ListCrons :many
select * from crons
where strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
order by name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountCrons :one
select count(*) from crons where strpos(lower(name), lower($1::text)) > 0;

-- name: LockCron :one
select revision from crons where public_id = $1 for update;

-- name: UpdateCron :exec
update crons
set cron = sqlc.arg('cron'), description = sqlc.arg('description'), is_active = sqlc.arg('is_active'),
    event_type = sqlc.arg('event_type'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteCron :exec
delete from crons where public_id = $1;
