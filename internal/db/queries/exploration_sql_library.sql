-- name: SaveExplorationSQL :exec
insert into exploration_sql_library (owner_id, entry) values ($1,$2);

-- name: ListExplorationSQL :many
select entry from exploration_sql_library where owner_id=$1 order by id desc;
