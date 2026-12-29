-- name: CreateDashboardLink :exec
insert into dashboard_links(id,dashboard_id,version,token_hash,password_hash,expires_at,policy)
values($1,$2,$3,$4,$5,$6,$7);

-- name: RevokeDashboardLink :execrows
delete from dashboard_links where dashboard_id=$1 and id=$2;

-- name: ListDashboardLinks :one
with access as (
    select dashboard_permission(sqlc.arg(dashboard_id)::uuid,sqlc.arg(actor)::uuid)::text as level
), links as (
    select id, version, expires_at, password_hash is not null as protected from active_dashboard_links
    where dashboard_id=sqlc.arg(dashboard_id) and (select level from access) in ('publish','manage')
)
select level, (select coalesce(jsonb_agg(links order by id), '[]'::jsonb) from links)::jsonb as items
from access where level is not null;

-- name: OpenDashboardLink :one
select id, dashboard_id, version, password_hash, policy from active_dashboard_links where token_hash=$1;

-- name: CheckDashboardLink :one
select id from active_dashboard_links where id=$1;
