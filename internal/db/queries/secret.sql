-- name: GetSecret :one
select value, host from secrets where name = $1;

-- name: LockRunSecret :one
select id, revision, value, host from secrets where name = $1 for share;

-- name: GetSecretMetadata :one
select s.id,s.name,s.host,s.revision,s.updated_at,s.updated_by_id,s.updated_by_login,
       source_permissions(s.id,sqlc.arg(actor)::uuid)::int as mask,
       script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from secrets s join source_access a on a.id=s.id
where (source_permissions(s.id,sqlc.arg(actor)::uuid) & 1) <> 0 and s.id=sqlc.arg(id);

-- name: LockSecretMetadata :one
select id, name, host, revision, updated_at, updated_by_id, updated_by_login
from secrets where id = $1 for update;

-- name: InsertSecret :one
insert into secrets (id, name, host, value, updated_by_id, updated_by_login)
values ($1, $2, $3, $4, $5, $6)
on conflict (name) do nothing
returning id, name, host, revision, updated_at, updated_by_id, updated_by_login;

-- name: ReplaceSecret :one
update secrets
set host = $2, value = $3, revision = revision + 1, updated_at = now(),
    updated_by_id = $4, updated_by_login = $5
where id = $1
returning id, name, host, revision, updated_at, updated_by_id, updated_by_login;

-- name: ListSecretMetadata :many
select s.id,s.name,s.host,s.revision,s.updated_at,s.updated_by_id,s.updated_by_login,
       source_permissions(s.id,sqlc.arg(actor)::uuid)::int as mask,
       script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage
from secrets s join source_access a on a.id=s.id
where (source_permissions(s.id,sqlc.arg(actor)::uuid) & 1) <> 0 and (not sqlc.arg(mine)::bool or a.owner_id=sqlc.arg(actor)::uuid)
    and strpos(lower(s.name),lower(sqlc.arg('q')::text)) > 0
order by s.name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountSecretMetadata :one
select count(*) from secrets s join source_access a on a.id=s.id
where (source_permissions(s.id,sqlc.arg(actor)::uuid) & 1) <> 0 and (not sqlc.arg(mine)::bool or a.owner_id=sqlc.arg(actor)::uuid)
    and strpos(lower(s.name),lower(sqlc.arg('q')::text)) > 0;

-- name: ListSecretUsage :many
select r.id, r.name, r.archived, source.node::json as node,
       coalesce(nullif(source.node->'properties'->>'secret',''), c.http_secret_name)::text as secret_name,
       (sqlc.narg(actor)::uuid is null or (
           (report_permissions(r.id,sqlc.narg(actor)::uuid) & 5)=5 and
           (c.id is null or (source_permissions(c.id,sqlc.narg(actor)::uuid) & 1) <> 0)
       ))::boolean as visible
from reports r
cross join lateral json_array_elements(report_dsl_for_queries(r.dsl)->'nodes') with ordinality as source(node, position)
left join connections c on c.kind='http' and c.name=source.node->>'connection'
    and nullif(source.node->'properties'->>'secret','') is null
where source.node->>'component' = 'src.http'
    and coalesce(nullif(source.node->'properties'->>'secret',''), c.http_secret_name) = any(sqlc.arg(secret_names)::text[])
order by r.name, source.position;

-- name: DeleteSecret :execrows
delete from secrets where name = $1;

-- name: LockHTTPCredential :one
select id, name, host, value from secrets
where id=sqlc.narg(id)::uuid or (sqlc.narg(id)::uuid is null and name=sqlc.arg(name))
for share;

-- name: ListHTTPSecretConnections :many
select id, (properties->>'base_url')::text as base_url,
       (properties->>'auth' = 'basic')::boolean as basic,
       (name not like '@report:%' and (source_permissions(id,sqlc.arg(actor)::uuid) & 1) <> 0)::boolean as visible
from connections
where http_secret_name = sqlc.arg(name)::text;
