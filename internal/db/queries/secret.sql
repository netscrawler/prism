-- name: UpsertSecret :exec
insert into secrets(name, value, host) values ($1, $2, $3)
on conflict (name) do update
set value = excluded.value, host = excluded.host, updated_at = now();

-- name: GetSecret :one
select value, host from secrets where name = $1;

-- name: ListSecrets :many
select name, host from secrets order by name;

-- name: DeleteSecret :execrows
delete from secrets where name = $1;

-- name: LockSecretReference :one
select name from secrets where name = $1 for key share;

-- name: LockSecretForDelete :one
select name from secrets where name = $1 for update;

-- name: ReportUsesSecret :one
select exists (
    select 1 from reports r
    cross join lateral json_array_elements(r.dsl->'nodes') as source(node)
    where source.node->>'component' = 'src.http'
      and source.node->'properties'->>'secret' = sqlc.arg(secret_name)::text
);
