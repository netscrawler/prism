-- name: DeliveryVersionKey :one
select secret from delivery_version_key where singleton;

-- name: InitDeliveryVersionKey :one
insert into delivery_version_key (secret) values ($1)
on conflict (singleton) do update set singleton = excluded.singleton
returning secret;

-- name: DeliveryDestination :one
select k.secret, r.type, r.remote_path, r.thread_id, c.chat_id, e.dest, e.copy
from recipients r
cross join delivery_version_key k
left join chats c on c.id = r.chat_id
left join email_templates e on e.id = r.email_id
where r.id = $1;
