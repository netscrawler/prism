-- name: GetScriptByName :one
select script from lua_scripts where name = $1;

-- name: SaveScriptIfAbsent :execrows
insert into lua_scripts(name, script) values ($1, $2)
on conflict (name) do nothing;

-- name: LockRunScript :one
select script from lua_scripts where name = $1 for share;
