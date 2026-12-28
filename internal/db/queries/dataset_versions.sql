-- name: LockDatasetPublications :exec
select pg_advisory_xact_lock(1381322323, 5);

-- name: CanUseDatasets :one
select not exists (select from unnest(sqlc.arg(ids)::uuid[]) as source(id)
                   where dataset_permission(source.id,sqlc.arg(actor)::uuid) is null);

-- name: PublishDataset :exec
insert into dataset_versions(dataset_id, version, name, description, definition)
select id, sqlc.arg(version)::bigint, name, description, draft from datasets where id=sqlc.arg(id);

-- name: ResolveDatasetVersion :one
select * from dataset_versions
where dataset_id = sqlc.arg(dataset_id) and (sqlc.arg(version)::bigint = 0 or version = sqlc.arg(version))
  and exists (select from datasets d where d.id=dataset_versions.dataset_id and not d.archived)
order by version desc limit 1;

-- name: ListDatasetVersions :one
with access as (
    select dataset_permission(sqlc.arg(dataset_id)::uuid,sqlc.arg(actor)::uuid)::text as level
), page as (
    select version, name, description, published_at from dataset_versions
    where dataset_id=sqlc.arg(dataset_id) and (select level from access) <> 'use'
    order by version desc limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select level, (select count(*) from dataset_versions v where v.dataset_id=sqlc.arg(dataset_id))::bigint as total,
       (select coalesce(jsonb_agg(page order by page.version desc), '[]'::jsonb) from page)::jsonb as items
from access where level is not null;

-- name: ReadDatasetVersion :one
with access as (
    select dataset_permission(sqlc.arg(dataset_id)::uuid,sqlc.arg(actor)::uuid)::text as level
)
select a.level, v.name, v.description, v.definition, v.published_at
from access a left join dataset_versions v on a.level <> 'use'
    and v.dataset_id = sqlc.arg(dataset_id) and v.version = sqlc.arg(version)
where a.level is not null;
