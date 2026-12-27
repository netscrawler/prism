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

-- name: LockManualDeliverySettings :exec
lock table integration_settings in share mode;

-- name: ActiveDeliveryBots :one
select coalesce(max(active->>'bot_id') filter (where channel = 'telegram'), '')::text as telegram,
       coalesce(max(active->>'bot_id') filter (where channel = 'max'), '')::text as max_id,
       (count(*) filter (where channel = 'smtp') > 0)::boolean as smtp,
       (count(*) filter (where channel = 'smb') > 0)::boolean as smb
from integration_settings where active->>'enabled' = 'true' and error_code = '';

-- name: DisabledReportCrons :many
select c.name, ((delivery_permissions(c.public_id,sqlc.arg(actor)::uuid)&3)<>0)::boolean as visible
from report_crons rc join crons c on c.id=rc.cron_id
where rc.report_id=sqlc.arg(report_id)::uuid and c.event_type=0 and not c.is_active
order by c.name;

-- name: PersonalRecipient :one
select email, telegram_id from accounts where id = $1;
