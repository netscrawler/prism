-- name: GetEditorDictionaryNames :one
with allowed_secrets as (
    select id,name,host from secrets where (source_permissions(id,sqlc.arg(actor)::uuid) & 2) <> 0
)
select
    array(select name from recipients where (delivery_permissions(public_id,sqlc.arg(actor)::uuid)&2)<>0 order by name)::text[] as recipients,
    array(select distinct title::text from chats where (delivery_permissions(public_id,sqlc.arg(actor)::uuid)&2)<>0 and btrim(title) <> '' order by title::text)::text[] as chats,
    array(select name from crons where event_type=0 and (delivery_permissions(public_id,sqlc.arg(actor)::uuid)&2)<>0 order by name)::text[] as crons,
    array(select name from allowed_secrets order by name)::text[] as secrets,
    array(select host from allowed_secrets order by name)::text[] as secret_hosts,
    array(select id from allowed_secrets order by name)::uuid[] as secret_ids;

-- name: ListEditorScripts :many
select s.name, script_permissions(s.id,sqlc.arg(actor)::uuid)::int as mask,
       script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from lua_scripts s join script_access a on a.script_id=s.id
where (script_permissions(s.id,sqlc.arg(actor)::uuid) & 2) <> 0
order by s.name;
