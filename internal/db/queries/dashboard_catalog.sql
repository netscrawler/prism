-- name: ListDashboards :one
with catalog as (
    select id, name, description, dashboard_permission(id, sqlc.arg(actor)::uuid)::text as level from dashboards
), visible as (
    select c.id, coalesce(p.name,c.name) as name, coalesce(p.description,c.description) as description, c.level
    from catalog c left join lateral (
        select name, description from dashboard_publications
        where dashboard_id=c.id order by version desc limit 1
    ) p on sqlc.arg(published)::boolean or c.level in ('view','export')
    where c.level is not null and (not sqlc.arg(published)::boolean or p.name is not null)
), page as (
    select * from visible order by name, id
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select (select count(*) from visible)::bigint as total,
       coalesce(jsonb_agg(page order by page.name, page.id), '[]'::jsonb)::jsonb as items
from page;

-- name: GetDashboard :one
with item as (
    select id, name, description, revision, dashboard_permission(id, sqlc.arg(actor)::uuid)::text as level
    from dashboards ds where ds.id=sqlc.arg(id)
)
select i.id, coalesce(p.name,i.name)::text as name, coalesce(p.description,i.description)::text as description,
       i.revision, i.level, (case when sqlc.arg(with_draft)::boolean and i.level in ('edit','publish','manage') then d.draft end)::json as draft
from item i join dashboards d using(id)
left join lateral (
    select name, description from dashboard_publications
    where dashboard_id=i.id order by version desc limit 1
) p on i.level in ('view','export')
where i.level is not null;

-- name: CreateDashboard :exec
insert into dashboards (id, owner_id, name, description, draft) values ($1,$2,$3,$4,$5);

-- name: UpdateDashboardDraft :exec
update dashboards set name=$1, description=$2, draft=$3, revision=revision+1 where id=$4;

-- name: ArchiveDashboard :exec
update dashboards set archived=true, revision=revision+1 where id=$1;

-- name: GetDashboardAccess :one
with item as (
    select id, owner_id, revision, dashboard_permission(id, sqlc.arg(actor)::uuid)::text as level
    from dashboards ds where ds.id=sqlc.arg(id)
)
select i.revision, i.level,
       (case when i.level='manage' then jsonb_build_object(
           'owner_id', i.owner_id,
           'everyone', (select level from dashboard_grants where dashboard_id=i.id and account_id is null and group_id is null),
           'users', coalesce((select jsonb_agg(jsonb_build_object('id', account_id, 'level', level) order by account_id)
                              from dashboard_grants where dashboard_id=i.id and account_id is not null), '[]'),
           'groups', coalesce((select jsonb_agg(jsonb_build_object('id', group_id, 'level', level) order by group_id)
                               from dashboard_grants where dashboard_id=i.id and group_id is not null), '[]')
       ) end)::jsonb as assignments
from item i where i.level is not null;

-- name: LockDashboard :one
select revision from dashboards where id=$1 for update;

-- name: UpdateDashboardOwner :exec
update dashboards set owner_id=$1, revision=revision+1 where id=$2;

-- name: ClearDashboardGrants :exec
delete from dashboard_grants where dashboard_id=$1;

-- name: InsertDashboardGrants :exec
insert into dashboard_grants(dashboard_id, account_id, group_id, level)
select sqlc.arg(dashboard_id)::uuid, id, null, level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'users') as u(id uuid,level dashboard_level)
union all
select sqlc.arg(dashboard_id)::uuid, null, id, level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'groups') as g(id uuid,level dashboard_level)
union all
select sqlc.arg(dashboard_id)::uuid, null, null, (sqlc.arg(input)::jsonb->>'everyone')::dashboard_level
where sqlc.arg(input)::jsonb->>'everyone' is not null;
