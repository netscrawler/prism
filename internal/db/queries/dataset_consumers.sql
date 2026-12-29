-- name: DatasetLifecycleAccess :one
with item as (
    select revision, archived, dataset_role(id,sqlc.arg(actor)::uuid)::text as level
    from datasets where id=sqlc.arg(id)
)
select revision, archived, level from item where level is not null and (not archived or level='manage');

-- name: DatasetInUse :one
select exists(select from dataset_dependencies(null) d where d.dataset_id=sqlc.arg(id)::uuid and d.kind is not null
    union all select from alert_rules where scope_kind='datasets' and sqlc.arg(id)::uuid=any(scope_ids));

-- name: ArchiveDataset :exec
update datasets set archived=true, revision=revision+1 where id=$1;

-- name: DeleteDataset :exec
delete from datasets where id=$1;

-- name: DatasetSourcesAvailable :one
select not exists(select from dataset_dependencies(sqlc.arg(sources)::jsonb) d where not d.available);

-- name: ClearDatasetSources :exec
delete from dataset_consumers where kind=$1 and consumer_id=$2;

-- name: InsertDatasetSources :exec
insert into dataset_consumers(kind,consumer_id,dataset_id,version)
select distinct sqlc.arg(kind)::text, sqlc.arg(consumer_id)::uuid, s.dataset_id, coalesce(s.version,0)
from jsonb_to_recordset(sqlc.arg(sources)::jsonb) as s(dataset_id uuid,version bigint);

-- name: ListDatasetConsumers :one
with access as (
    select dataset_permission(sqlc.arg(dataset_id)::uuid,sqlc.arg(actor)::uuid)::text as level
), consumers as (
    select distinct c.kind::text as kind, c.consumer_id::uuid as id from dataset_dependencies(null) c
    where c.dataset_id=sqlc.arg(dataset_id) and (select level from access) <> 'use'
), visible as (
    select c.kind, d.id, d.name, '/datasets/' || d.id as href
    from consumers c join datasets d using(id)
    where c.kind='dataset' and dataset_permission(d.id,sqlc.arg(actor)::uuid) is not null
    union all
    select c.kind, r.id, r.name, '/reports/' || r.id
    from consumers c join reports r using(id)
    where c.kind='report' and ((report_permissions(r.id,sqlc.arg(actor)::uuid) & 5)=5 or
        (r.active and not r.archived and (report_permissions(r.id,sqlc.arg(actor)::uuid) & 3)<>0))
    union all
    select c.kind, b.id, coalesce(p.name,b.name), '/dashboards/' || b.id
    from consumers c join dashboards b using(id)
    cross join lateral dashboard_permission(b.id,sqlc.arg(actor)::uuid) as g(level)
    left join lateral (
        select name, dataset_ids from dashboard_publications
        where dashboard_id=b.id order by version desc limit 1
    ) p on g.level in ('view','export')
    where c.kind='dashboard' and (g.level in ('edit','publish','manage')
        or sqlc.arg(dataset_id)::uuid=any(p.dataset_ids))
), page as (
    select * from visible order by name,kind,id
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select level, (select count(*) from visible)::bigint as total,
       (select coalesce(jsonb_agg(page order by page.name,page.kind,page.id), '[]'::jsonb) from page)::jsonb as items
from access where level is not null;

-- name: LocalDatasetFiles :many
select file_id from dataset_results where dataset_id=$1 and size_bytes>0;
