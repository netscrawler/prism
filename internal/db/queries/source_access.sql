-- name: LockConnectionAccess :one
select c.id from connections c join source_access a on a.id=c.id
where c.id=$1 for update of c,a;

-- name: LockSecretAccess :one
select s.id from secrets s join source_access a on a.id=s.id
where s.id=$1 for update of s,a;

-- name: GetSourceAccess :one
select sqlc.embed(a), source_permissions(a.id,sqlc.arg(actor)::uuid)::int as mask,
       script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       array(select group_id from source_access_groups where source_id=a.id order by group_id)::uuid[] as group_ids
from source_access a
where a.id=sqlc.arg(id) and a.resource=sqlc.arg(resource)
    and (a.resource <> 'connection' or connection_in_scope(a.id,sqlc.narg(report_id)::uuid,
        sqlc.narg(draft_id)::uuid,sqlc.arg(actor)::uuid))
    and (source_permissions(a.id,sqlc.arg(actor)::uuid) & 1) <> 0;

-- name: UpdateSourceAccess :exec
update source_access set owner_id=sqlc.arg(owner_id), owner_mask=sqlc.arg(owner_mask),
    group_mask=sqlc.arg(group_mask), everyone_mask=sqlc.arg(everyone_mask), revision=revision+1
where id=sqlc.arg(id);

-- name: ReplaceSourceAccessGroups :exec
with removed as (
    delete from source_access_groups
    where source_id=sqlc.arg(source_id)::uuid and not (group_id=any(sqlc.arg(ids)::uuid[]))
)
insert into source_access_groups(source_id,group_id)
select sqlc.arg(source_id)::uuid, unnest(sqlc.arg(ids)::uuid[])
on conflict (source_id,group_id) do nothing;

-- name: BumpSourceAccessForGroup :exec
update source_access set revision=revision+1
where id in (select source_id from source_access_groups where group_id=$1);
