-- name: SetDeliveryCreator :exec
update delivery_access set creator_id=sqlc.arg(actor)::uuid, owner_id=sqlc.arg(actor)::uuid
where id=sqlc.arg(id);

-- name: CheckSharedActions :one
select delivery_permissions(id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(id,sqlc.arg(actor)::uuid)::boolean as can_manage
from delivery_access where id=sqlc.arg(id) and resource=sqlc.arg(resource);

-- name: CreateRecipient :one
insert into recipients(name, remote_path, chat_id, thread_id, email_id, type, need_delete_after_end_of_day, public_id)
values ($1, sqlc.narg(remote_path), sqlc.narg(chat_id), sqlc.narg(thread_id), sqlc.narg(email_id), sqlc.narg(type), sqlc.narg(need_delete_after_end_of_day), sqlc.arg(public_id))
returning id;

-- name: GetRecipient :one
select r.id, r.public_id, r.revision, r.name, r.type, c.public_id as chat_public_id, r.thread_id,
       r.need_delete_after_end_of_day, r.remote_path, r.email_id, e.dest, e.copy, e.subject, e.body,
       delivery_permissions(r.public_id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(r.public_id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       coalesce(delivery_permissions(c.public_id,sqlc.arg(actor)::uuid),0)::int as chat_mask
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where r.public_id = sqlc.arg(public_id);

-- name: ListRecipients :many
select r.id, r.public_id, r.revision, r.name, r.type, c.public_id as chat_public_id, r.thread_id,
       r.need_delete_after_end_of_day, r.remote_path, r.email_id, e.dest, e.copy, e.subject, e.body,
       delivery_permissions(r.public_id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(r.public_id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       coalesce(delivery_permissions(c.public_id,sqlc.arg(actor)::uuid),0)::int as chat_mask
from recipients r
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
  and delivery_permissions(r.public_id,sqlc.arg(actor)::uuid) & sqlc.arg(required_mask)::int = sqlc.arg(required_mask)::int
order by r.name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountRecipients :one
select count(*) from recipients r
where strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
  and delivery_permissions(r.public_id,sqlc.arg(actor)::uuid) & sqlc.arg(required_mask)::int = sqlc.arg(required_mask)::int;

-- name: LockRecipient :one
select t.revision from recipients t join delivery_access a on a.id=t.public_id where t.public_id = $1 for update of t,a;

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

-- name: InsertDiscoveredChat :one
insert into chats (public_id, ch_type, chat_id, title, type, is_active, membership, event_time_ms, event_id, event_membership)
values (sqlc.arg(public_id), sqlc.arg(ch_type), sqlc.arg(chat_id), sqlc.narg(title), sqlc.arg(type), false,
        sqlc.arg(membership), sqlc.arg(event_time_ms), sqlc.arg(event_id), sqlc.arg(event_membership))
on conflict (chat_id, ch_type) do nothing
returning *;

-- name: LockDiscoveredChat :one
select * from chats where ch_type = $1 and chat_id = $2 for update;

-- name: ChatsForSync :many
select * from chats where ch_type = $1 order by id for update;

-- name: SaveChatMembership :exec
update chats set title = $2, type = $3, membership = $4, event_time_ms = $5, event_id = $6,
    event_membership = $7, membership_epoch = membership_epoch + 1, revision = $8
where id = $1;

-- name: ChatDeliveryFacts :one
select c.is_active, c.membership, coalesce(t.closed,false)::boolean as closed
from chats c
left join telegram_topics t on t.chat_id=c.id and t.thread_id=sqlc.arg(thread_id)::bigint
where c.ch_type=sqlc.arg(channel) and c.chat_id=sqlc.arg(chat_id);

-- name: RecipientDeliveryFacts :many
select r.id, r.public_id, coalesce(r.type,'')::text as channel, c.public_id as chat_public_id,
       coalesce(c.is_active,false)::boolean as active, coalesce(c.membership,'')::text as membership,
       coalesce(t.closed,false)::boolean as closed,
       (delivery_permissions(r.public_id,sqlc.arg(actor)::uuid)&1)<>0 as recipient_visible,
       coalesce((delivery_permissions(c.public_id,sqlc.arg(actor)::uuid)&1)<>0,false)::boolean as chat_visible
from recipients r
left join chats c on c.id=r.chat_id and c.ch_type=r.type
left join telegram_topics t on t.chat_id=c.id and t.thread_id=r.thread_id
where r.id=any(sqlc.arg(ids)::int[]);

-- name: GetChat :one
select * from chats where public_id = $1;

-- name: ListManagedChats :many
select sqlc.embed(chats), delivery_permissions(public_id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(public_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from chats
where (sqlc.arg('q')::text = '' or (sqlc.arg(required_mask)::int = 1 and strpos(chat_id::text, sqlc.arg('q')::text) > 0)
      or strpos(lower(title), lower(sqlc.arg('q')::text)) > 0)
  and delivery_permissions(public_id,sqlc.arg(actor)::uuid) & sqlc.arg(required_mask)::int = sqlc.arg(required_mask)::int
order by case when sqlc.arg(required_mask)::int = 1 then chat_id end, title, public_id
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountChats :one
select count(*) from chats
where (sqlc.arg('q')::text = '' or (sqlc.arg(required_mask)::int = 1 and strpos(chat_id::text, sqlc.arg('q')::text) > 0)
      or strpos(lower(title), lower(sqlc.arg('q')::text)) > 0)
  and delivery_permissions(public_id,sqlc.arg(actor)::uuid) & sqlc.arg(required_mask)::int = sqlc.arg(required_mask)::int;

-- name: LockChat :one
select t.revision from chats t join delivery_access a on a.id=t.public_id where t.public_id = $1 for update of t,a;

-- name: FindChatForRecipient :one
select c.id, c.ch_type from chats c join delivery_access a on a.id=c.public_id
where c.public_id = $1 for key share of c for share of a;

-- name: UpdateChat :exec
update chats
set title = sqlc.arg('title'), description = sqlc.arg('description'),
    is_active = sqlc.arg('is_active'), revision = revision + 1
where public_id = sqlc.arg('public_id');

-- name: DeleteManagedChat :exec
delete from chats where public_id = $1;

-- name: CreateCron :one
insert into crons(cron, name, description, is_active, public_id) values ($1, $2, $3, $4, $5) returning id;

-- name: GetCron :one
select * from crons where event_type = 0 and public_id = $1;

-- name: ListCrons :many
select sqlc.embed(crons), delivery_permissions(public_id,sqlc.arg(actor)::uuid)::int as mask,
       delivery_manager(public_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from crons
where event_type = 0 and strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
  and delivery_permissions(public_id,sqlc.arg(actor)::uuid) & sqlc.arg(required_mask)::int = sqlc.arg(required_mask)::int
order by name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountCrons :one
select count(*) from crons
where event_type = 0 and strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
  and delivery_permissions(public_id,sqlc.arg(actor)::uuid) & sqlc.arg(required_mask)::int = sqlc.arg(required_mask)::int;

-- name: LockCron :one
select t.revision from crons t join delivery_access a on a.id=t.public_id where t.event_type = 0 and t.public_id = $1 for update of t,a;

-- name: UpdateCron :exec
update crons
set cron = sqlc.arg('cron'), description = sqlc.arg('description'), is_active = sqlc.arg('is_active'),
    revision = revision + 1
where event_type = 0 and public_id = sqlc.arg('public_id');

-- name: DeleteCron :exec
delete from crons where event_type = 0 and public_id = $1;
