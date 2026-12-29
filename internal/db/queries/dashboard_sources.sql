-- name: DashboardSourceGraph :one
select draft from dashboards where id=sqlc.arg(id) and dashboard_permission(id,sqlc.arg(actor)::uuid) is not null for share;

-- name: CurrentDashboardGraph :one
select version, definition, name, description from dashboard_publications where dashboard_id=$1 order by version desc limit 1;

-- name: ApproveDashboardSource :exec
insert into dashboard_sources (dashboard_id, connection_id, dataset_id)
values ($1,$2,$3) on conflict do nothing;

-- name: RevokeDashboardSource :exec
delete from dashboard_sources where dashboard_id=$1 and (connection_id=$2 or dataset_id=$3);

-- name: PruneDashboardSources :exec
delete from dashboard_sources where dashboard_id=$1 and (
    connection_id is not null and connection_id <> all(sqlc.arg(connections)::uuid[]) or
    dataset_id is not null and dataset_id <> all(sqlc.arg(datasets)::uuid[])
);

-- name: DashboardSourceApproved :one
select exists(select from dashboard_sources
    where dashboard_id=$1 and (connection_id=$2 or dataset_id=$3) for share);

-- name: InvalidateDashboardConnection :exec
delete from dashboard_sources where connection_id=$1;

-- name: CurrentDashboardVersion :one
select version, name from dashboard_publications where dashboard_id=$1 order by version desc limit 1;
