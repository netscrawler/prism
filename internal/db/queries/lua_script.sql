-- name: GetScriptByName :one
select script from lua_scripts where name = $1;

-- name: LockRunScript :one
select script from lua_scripts where name = $1 for share;

-- name: ListScripts :many
select public_id, name, revision from lua_scripts
where strpos(lower(name collate "C"), lower(sqlc.arg('q')::text collate "C")) > 0
order by name collate "C"
limit sqlc.arg('limit')::int offset sqlc.arg('offset')::bigint;

-- name: CountScripts :one
select count(*) from lua_scripts
where strpos(lower(name collate "C"), lower($1::text collate "C")) > 0;

-- name: GetScript :one
select * from lua_scripts where public_id = $1;

-- name: LockScript :one
select * from lua_scripts where public_id = $1 for update;

-- name: ReserveScriptName :execrows
insert into script_names (name_norm) values ($1) on conflict do nothing;

-- name: InsertScript :one
insert into lua_scripts (name, script, public_id) values ($1, $2, $3)
returning *;

-- name: UpdateScript :one
update lua_scripts
set script = $2, revision = revision + 1
where id = $1
returning *;

-- name: DeleteScript :exec
delete from lua_scripts where id = $1;

-- name: AppendScriptVersion :exec
insert into script_versions (script_id, version, code, author_id, author_login, comment)
select id, revision::int, script, sqlc.narg(author_id), sqlc.arg(author_login), sqlc.narg(comment)
from lua_scripts where id = sqlc.arg(script_id);

-- name: ListScriptVersions :many
select v.version, v.author_id, v.author_login, v.created_at, v.comment
from lua_scripts s join script_versions v on v.script_id = s.id
where s.public_id = $1
order by v.version desc
limit sqlc.arg('limit')::int offset sqlc.arg('offset')::bigint;

-- name: CountScriptVersions :one
select count(v.version) from lua_scripts s left join script_versions v on v.script_id = s.id
where s.public_id = $1
group by s.id;

-- name: GetScriptVersion :one
select v.version, v.code, v.author_id, v.author_login, v.created_at, v.comment
from lua_scripts s join script_versions v on v.script_id = s.id
where s.public_id = $1 and v.version = $2;

-- name: ListScriptUsage :many
select distinct r.id, r.name, r.archived,
       (source.node->'properties'->>'script_name')::text as script_name
from reports r
cross join lateral json_array_elements(report_dsl_for_queries(r.dsl)->'nodes') as source(node)
where source.node->>'component' = 'xf.lua'
  and (source.node->'properties'->>'script_name')::text collate "C" = any(sqlc.arg(script_names)::text[])
order by r.name, r.id;
