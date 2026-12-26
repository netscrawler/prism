-- name: GetEditorDictionaryNames :one
select
    array(select name from recipients order by name)::text[] as recipients,
    array(select distinct title::text from chats where btrim(title) <> '' order by title::text)::text[] as chats,
    array(select name from crons order by name)::text[] as crons,
    array(select name from secrets order by name)::text[] as secrets,
    array(select host from secrets order by name)::text[] as secret_hosts;

-- name: ListEditorScripts :many
select s.name, script_permissions(s.id,sqlc.arg(actor)::uuid)::int as mask,
       script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from lua_scripts s join script_access a on a.script_id=s.id
where (script_permissions(s.id,sqlc.arg(actor)::uuid) & 2) <> 0
order by s.name;
