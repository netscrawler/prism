-- name: UpsertSecret :exec
insert into secrets(name, value, host, id) values ($1, $2, $3, $4)
on conflict (name) do update
set value = excluded.value, host = excluded.host, revision = secrets.revision + 1,
    updated_at = now(), updated_by_id = null, updated_by_login = 'ctl';

-- name: GetSecret :one
select value, host from secrets where name = $1;

-- name: LockRunSecret :one
select id, revision, value, host from secrets where name = $1 for share;

-- name: ListSecrets :many
select name, host from secrets order by name;

-- name: GetSecretMetadata :one
select id, name, host, revision, updated_at, updated_by_id, updated_by_login
from secrets where id = $1;

-- name: LockSecretMetadata :one
select id, name, host, revision, updated_at, updated_by_id, updated_by_login
from secrets where id = $1 for update;

-- name: LockSecretMetadataByName :one
select id, name, host, revision, updated_at, updated_by_id, updated_by_login
from secrets where name = $1 for update;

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
select id, name, host, revision, updated_at, updated_by_id, updated_by_login
from secrets
where strpos(lower(name), lower(sqlc.arg('q')::text)) > 0
order by name
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CountSecretMetadata :one
select count(*) from secrets where strpos(lower(name), lower($1::text)) > 0;

-- name: ListSecretUsage :many
select r.id, r.name, r.archived, source.node::json as node,
       (source.node->'properties'->>'secret')::text as secret_name
from reports r
cross join lateral json_array_elements(report_dsl_for_queries(r.dsl)->'nodes') with ordinality as source(node, position)
where source.node->>'component' = 'src.http'
    and (source.node->'properties'->>'secret') = any(sqlc.arg(secret_names)::text[])
order by r.name, source.position;

-- name: DeleteSecret :execrows
delete from secrets where name = $1;

-- name: LockSecretReference :one
select name from secrets where name = $1 for key share;

-- name: LockSecretForDelete :one
select name from secrets where name = $1 for update;

-- name: ReportUsesSecret :one
select exists (
    select 1 from reports r
    cross join lateral json_array_elements(report_dsl_for_queries(r.dsl)->'nodes') as source(node)
    where source.node->>'component' = 'src.http'
      and source.node->'properties'->>'secret' = sqlc.arg(secret_name)::text
);
