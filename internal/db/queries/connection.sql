-- name: InsertConnection :exec
insert into connections (id, name, kind, properties, secrets, updated_by_id, updated_by_login)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: GetConnection :one
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login
from connections
where kind = $1 and name = $2;

-- name: GetConnectionByID :one
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login
from connections
where id = $1;

-- name: ListConnections :many
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login
from connections
where sqlc.arg(kind)::text = '' or kind = sqlc.arg(kind)::text
order by name, id;

-- name: GetConnectionStamp :one
select id, revision from connections where kind = $1 and name = $2;

-- name: LockRunConnection :one
select * from connections where kind = $1 and name = $2 for share;

-- name: LockConnectionByID :one
select id, name, kind, properties, secrets, revision, updated_at, updated_by_id, updated_by_login
from connections
where id = $1 for update;

-- name: LockGrafanaForPrometheus :one
select id from connections where kind = 'grafana' and name = $1 for share;

-- name: UpdateConnection :one
update connections
set properties = $1, secrets = $2, updated_by_id = $3, updated_by_login = $4,
    revision = revision + 1, updated_at = now()
where id = $5
returning revision, updated_at;

-- name: DeleteConnection :exec
delete from connections where id = $1;

-- name: GetConnectionStats :one
select count(*) as total, count(secrets) > 0 as has_secrets from connections;

-- name: HasConnectionKind :one
select exists(select 1 from connections where kind = $1);

-- name: LockConnectionImport :exec
-- First key is the CONN namespace. The two-integer key space is separate from bigint account locks.
select pg_advisory_xact_lock(1129270862, 1);

-- name: LockReportConnection :one
select kind, coalesce(properties->>'grafana', '')::text as grafana
from connections
where name = sqlc.arg(name) and kind = any(sqlc.arg(kinds)::text[])
order by kind limit 1 for share;

-- name: ConnectionNameExists :one
select exists(select 1 from connections where name = $1);

-- name: ListPrometheusUsingGrafana :many
select name from connections
where kind = 'prometheus' and properties->>'grafana' = sqlc.arg(grafana_name)::text;

-- name: ListPrometheusIDsUsingGrafana :many
select id from connections
where kind = 'prometheus' and properties->>'grafana' = sqlc.arg(grafana_name)::text
order by id;

-- name: ListConnectionNames :many
select name, kind
from connections
order by name, kind;
