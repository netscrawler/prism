-- name: ListDatasets :one
with catalog as (
    select id, name, description, dataset_permission(id, sqlc.arg(actor)::uuid)::text as level from datasets
), visible as (
    select * from catalog where level is not null
), page as (
    select v.*, dataset_connection_warning(v.id, sqlc.arg(actor)::uuid)::boolean as connection_warning,
           nullif(exists (select from dataset_versions where dataset_id=v.id), false) as published
    from visible v order by v.name, v.id
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select (select count(*) from visible)::bigint as total,
       coalesce(jsonb_agg(page order by page.name, page.id), '[]'::jsonb)::jsonb as items
from page;

-- name: GetDataset :one
with item as (
    select id, name, description, dataset_permission(id, sqlc.arg(actor)::uuid)::text as level
    from datasets ds where ds.id=sqlc.arg(id)
)
select i.*, d.revision, dataset_connection_warning(i.id, sqlc.arg(actor)::uuid)::boolean as connection_warning,
       (case when i.level <> 'use' then d.draft end)::json as graph,
       (v.version is not null)::boolean as published,
       (i.level <> 'use' and d.draft->>'materialization' is not null)::boolean as draft_materialized,
       (i.level in ('edit', 'manage') and v.definition->>'materialization' is not null)::boolean as published_materialized,
       stats.size_bytes::bigint as size_bytes, stats.last_updated_at::timestamptz as last_updated_at,
       stats.refresh_failed::boolean as refresh_failed
from item i join datasets d using(id)
left join lateral (
    select version, definition from dataset_versions where dataset_id=i.id order by version desc limit 1
) v on true
cross join lateral (
    -- Ноль означает неучтённый размер внешней таблицы или старого файла.
    select case when min(r.size_bytes)>0 then sum(r.size_bytes) else 0 end as size_bytes,
           max(r.created_at) as last_updated_at, coalesce(bool_or(r.refresh_failed), false) as refresh_failed
    from (
        select distinct on (plan_key) size_bytes, created_at, refresh_failed
        from dataset_results where dataset_id=i.id and version=v.version
        order by plan_key, id desc
    ) r
) stats
where i.level is not null;

-- name: GetDatasetAccess :one
with item as (
    select id, owner_id, revision, dataset_permission(id, sqlc.arg(actor)::uuid)::text as level
    from datasets ds where ds.id=sqlc.arg(id)
)
select i.revision, i.level,
       (case when i.level='manage' then jsonb_build_object(
           'owner_id', i.owner_id,
           'everyone', (select level from dataset_grants where dataset_id=i.id and account_id is null and group_id is null),
           'users', coalesce((select jsonb_agg(jsonb_build_object('id', account_id, 'level', level) order by account_id)
                              from dataset_grants where dataset_id=i.id and account_id is not null), '[]'),
           'groups', coalesce((select jsonb_agg(jsonb_build_object('id', group_id, 'level', level) order by group_id)
                               from dataset_grants where dataset_id=i.id and group_id is not null), '[]')
       ) end)::jsonb as assignments
from item i where i.level is not null;

-- name: LockDataset :one
select revision from datasets where id=$1 for update;

-- name: UpdateDatasetOwner :exec
update datasets set owner_id=$1, revision=revision+1 where id=$2;

-- name: ClearDatasetGrants :exec
delete from dataset_grants where dataset_id=$1;

-- name: InsertDatasetGrants :exec
insert into dataset_grants(dataset_id, account_id, group_id, level)
select sqlc.arg(dataset_id)::uuid, id, null, level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'users') as u(id uuid,level dataset_level)
union all
select sqlc.arg(dataset_id)::uuid, null, id, level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'groups') as g(id uuid,level dataset_level)
union all
select sqlc.arg(dataset_id)::uuid, null, null, (sqlc.arg(input)::jsonb->>'everyone')::dataset_level
where sqlc.arg(input)::jsonb->>'everyone' is not null;

-- name: LockDatasetUsers :many
-- Удаление учётки уже могло заблокировать её и ждать этот набор.
select id from accounts where id = any(sqlc.arg(ids)::uuid[]) for key share skip locked;
