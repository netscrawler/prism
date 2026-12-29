-- name: PublishDashboard :exec
insert into dashboard_publications(dashboard_id, version, name, description, definition, dataset_ids, author_id)
select d.id, (select coalesce(max(version),0)+1 from dashboard_publications where dashboard_id=d.id),
       d.name, d.description, d.draft,
       array(select distinct dataset_id from dataset_consumers where kind='dashboard' and consumer_id=d.id),
       sqlc.arg(author_id)::uuid
from dashboards d where d.id=sqlc.arg(id);

-- name: ListDashboardPublications :one
with access as (
    select dashboard_permission(sqlc.arg(dashboard_id)::uuid,sqlc.arg(actor)::uuid)::text as level
), page as (
    select version, name, description, published_at, author_id from dashboard_publications
    where dashboard_id=sqlc.arg(dashboard_id) and (select level from access) in ('edit','publish','manage')
    order by version desc limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select level, (select count(*) from dashboard_publications v where v.dashboard_id=sqlc.arg(dashboard_id))::bigint as total,
       (select coalesce(jsonb_agg(page order by page.version desc), '[]'::jsonb) from page)::jsonb as items
from access where level is not null;

-- name: ReadDashboardPublication :one
with access as (
    select dashboard_permission(sqlc.arg(dashboard_id)::uuid,sqlc.arg(actor)::uuid)::text as level
)
select a.level, v.name, v.description, v.definition, v.published_at, v.author_id
from access a left join dashboard_publications v on a.level in ('edit','publish','manage')
    and v.dashboard_id=sqlc.arg(dashboard_id) and v.version=sqlc.arg(version)
where a.level is not null;
