-- name: CreateDatasetDraft :one
insert into datasets (id, owner_id, name, description, draft)
select sqlc.arg(id)::uuid, a.id, sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(draft)::json
from accounts a where a.id = sqlc.arg(owner_id)
returning revision;

-- name: GetDatasetDraft :one
select * from datasets where id = $1 and owner_id = $2;

-- name: UpdateDatasetDraft :one
update datasets
set name = $1, description = $2, draft = $3, revision = revision + 1
where id = $4 and revision = $5 and dataset_permission(id,sqlc.arg(actor)::uuid) in ('edit','manage')
returning revision;
