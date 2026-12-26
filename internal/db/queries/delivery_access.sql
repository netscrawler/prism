-- name: GetDeliveryAccess :one
select sqlc.embed(a), delivery_manager(a.id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       array(select group_id from delivery_access_groups where delivery_id=a.id order by group_id)::uuid[] as group_ids
from delivery_access a left join alert_rules r on a.resource='alert_rule' and r.id=a.id
where a.id=sqlc.arg(id) and a.resource=sqlc.arg(resource)
    and (delivery_permissions(a.id,sqlc.arg(actor)::uuid) & 1) <> 0
    and (r.id is null or delivery_scope_visible(r.scope_kind,r.scope_ids,sqlc.arg(actor)::uuid));

-- name: UpdateDeliveryAccess :exec
update delivery_access set owner_id=sqlc.arg(owner_id), owner_mask=sqlc.arg(owner_mask),
    group_mask=sqlc.arg(group_mask), everyone_mask=sqlc.arg(everyone_mask), revision=revision+1
where id=sqlc.arg(id);

-- name: ReplaceDeliveryAccessGroups :exec
with removed as (
    delete from delivery_access_groups
    where delivery_id=sqlc.arg(delivery_id)::uuid and not (group_id=any(sqlc.arg(ids)::uuid[]))
)
insert into delivery_access_groups(delivery_id,group_id)
select sqlc.arg(delivery_id)::uuid, unnest(sqlc.arg(ids)::uuid[])
on conflict (delivery_id,group_id) do nothing;

-- name: BumpDeliveryAccessForGroup :exec
update delivery_access set revision=revision+1
where id in (select delivery_id from delivery_access_groups where group_id=$1);

-- name: ListAlertGroups :many
select id, name, name_norm, created_at, revision, description
from access_groups
where delivery_scope_visible('groups',array[id],sqlc.arg(actor)::uuid)
order by name_norm;

-- name: CheckDeliveryUse :one
select ((delivery_permissions(sqlc.arg(id)::uuid,sqlc.arg(actor)::uuid)&2)<>0)::boolean as allowed;

-- name: EligibleDeliveryOwners :many
select u.id from accounts u
left join alert_rules r on r.id=sqlc.arg(object_id)::uuid
where not u.disabled and not u.ad_denied
    and (sqlc.narg(candidate)::uuid is null or u.id=sqlc.narg(candidate)::uuid)
    and (u.role='admin' or (u.role='editor' and 'manage_delivery'=any(u.permissions)
        and (r.id is null or delivery_scope_visible(r.scope_kind,r.scope_ids,u.id))));
