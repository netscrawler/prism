-- name: ApproveDatasetConnection :exec
insert into dataset_connections(dataset_id, connection_id, approved)
values ($1, $2, true)
on conflict (dataset_id, connection_id) do update set approved=true;

-- name: RevokeDatasetConnection :exec
update dataset_connections set approved=false, write_approved=false where dataset_id=$1 and connection_id=$2;

-- name: InvalidateDatasetPermissions :exec
update dataset_connections set approved=false, write_approved=false
where connection_id=$1 and (approved or write_approved);

-- name: DatasetConnectionApproved :one
select exists(select from dataset_connections where dataset_id=$1 and connection_id=$2 and approved for share);

-- name: DatasetConnectionManager :one
select c.revision, script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from connections c join source_access a on a.id=c.id
where c.id=sqlc.arg(id) and c.name not like '@report:%'
    and (source_permissions(c.id,sqlc.arg(actor)::uuid) & 1) <> 0;

-- name: LockDatasetConnection :one
select id from connections where id=$1 for share;

-- name: LockDatasetStorage :one
select id from connections where name=$1 and name not like '@report:%'
    and kind='postgres' and properties->'read_only'='false'::jsonb for share;

-- name: ApproveDatasetWrite :exec
insert into dataset_connections(dataset_id, connection_id, approved, write_approved)
values ($1, $2, false, true)
on conflict (dataset_id, connection_id) do update set write_approved=true;

-- name: DatasetWriteApproved :one
select exists(select from dataset_connections where dataset_id=$1 and connection_id=$2 and write_approved for share);
