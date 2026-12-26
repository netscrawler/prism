-- name: CreateScriptAccess :exec
insert into script_access(script_id, creator_id, owner_id)
values (sqlc.arg(script_id), sqlc.arg(actor)::uuid, sqlc.arg(actor)::uuid);

-- name: GetScriptAccess :one
select sqlc.embed(a), script_permissions(s.id,sqlc.arg(actor)::uuid)::int as mask,
       array(select group_id from script_access_groups where script_id=s.id order by group_id)::uuid[] as group_ids
from lua_scripts s join script_access a on a.script_id=s.id
where s.public_id=sqlc.arg(public_id) and (script_permissions(s.id,sqlc.arg(actor)::uuid) & 1) <> 0;

-- name: ListScriptOwners :many
select id, login from accounts
where role in ('admin','editor') and not disabled and not ad_denied
order by login;

-- name: LockScriptOwner :one
select id from accounts
where id=$1 and role in ('admin','editor') and not disabled and not ad_denied
-- При удалении группы учётки могут блокироваться в обратном порядке.
for share skip locked;

-- name: UpdateScriptAccess :exec
update script_access set owner_id=sqlc.arg(owner_id), owner_mask=sqlc.arg(owner_mask),
    group_mask=sqlc.arg(group_mask), everyone_mask=sqlc.arg(everyone_mask), revision=revision+1
where script_id=sqlc.arg(script_id);

-- name: ReplaceScriptAccessGroups :exec
with removed as (
    delete from script_access_groups
    where script_id=sqlc.arg(script_id)::int and not (group_id=any(sqlc.arg(ids)::uuid[]))
)
insert into script_access_groups(script_id,group_id)
select sqlc.arg(script_id)::int, unnest(sqlc.arg(ids)::uuid[])
on conflict (script_id,group_id) do nothing;

-- name: BumpScriptAccessForGroup :exec
update script_access set revision=revision+1
where script_id in (select script_id from script_access_groups where group_id=$1);
