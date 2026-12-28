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
where id = $4 and owner_id = $5 and revision = $6
returning revision;
