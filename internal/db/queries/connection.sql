-- name: InsertConnection :exec
insert into connections (id, name, kind, properties, secrets, updated_by_id, updated_by_login, http_secret_name)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetConnection :one
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login, http_secret_name
from connections
where kind = $1 and name = $2;

-- name: GetConnectionByID :one
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login, http_secret_name
from connections
where id = $1;

-- name: GetConnectionStamp :one
select id, revision from connections where kind = $1 and name = $2;

-- name: LockRunConnection :one
select * from connections where kind = $1 and name = $2 for share;

-- name: LockConnectionByID :one
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login, http_secret_name
from connections
where id = $1 for update;

-- name: LockGrafanaForPrometheus :one
select id from connections where kind = 'grafana' and name not like '@report:%' and name = $1 for share;

-- name: UpdateConnection :one
update connections
set properties = $1, secrets = $2, updated_by_id = $3, updated_by_login = $4, http_secret_name = $6,
    revision = revision + 1, updated_at = now()
where id = $5
returning revision, updated_at;

-- name: DeleteConnection :exec
delete from connections where id = $1;

-- name: GetConnectionStats :one
select count(*) as total, count(secrets) > 0 as has_secrets from connections;

-- name: LockReportConnection :one
select id, kind, coalesce(properties->>'grafana', '')::text as grafana, http_secret_name
from connections where name=$1 for share;

-- name: CanUseReportSource :one
-- После блокировки подключения или секрета виден завершившийся параллельный отзыв.
select (source_permissions(sqlc.arg(id)::uuid, sqlc.arg(actor)::uuid) & 2) <> 0 as allowed;

-- name: CanCompletePostgres :one
select exists(select from connections where kind='postgres' and name=sqlc.arg(name)
    and (source_permissions(id,sqlc.arg(actor)::uuid) & 2) <> 0);

-- name: ListPrometheusUsingGrafana :many
select name from connections
where kind = 'prometheus' and properties->>'grafana' = sqlc.arg(grafana_name)::text;

-- name: ListConnectionNames :many
select id, name, kind, coalesce(sc.display_name,c.name)::text as display_name,
       case when kind = 'http' then coalesce(properties->>'base_url', '') else '' end::text as base_url
from connections c left join report_connections sc on sc.connection_id=c.id
where connection_in_scope(c.id,sqlc.narg(report_id)::uuid,sqlc.narg(draft_id)::uuid,sqlc.arg(actor)::uuid)
    and (source_permissions(id,sqlc.arg(actor)::uuid) & 2) <> 0
    and (c.http_secret_name is null or exists (
        select from secrets s where s.name=c.http_secret_name
        and (source_permissions(s.id,sqlc.arg(actor)::uuid) & 2) <> 0
    ))
    and (kind <> 'prometheus' or coalesce(properties->>'grafana','') = '' or exists (
        select from connections g where g.kind='grafana' and g.name=c.properties->>'grafana'
        and (source_permissions(g.id,sqlc.arg(actor)::uuid) & 2) <> 0
    ))
order by name;
