-- name: LockExplorationOwner :exec
select id from accounts where id=$1 for no key update;

-- name: RecordExploration :exec
insert into exploration_history (
    id, owner_id, started_at, duration_ms, kind, connection_name, schema_name,
    table_name, row_limit, status, error_code, row_count, bytes, finished_at, sql_text, params, exploration_id
) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17);

-- name: SaveExplorationResult :exec
insert into exploration_results(execution_id, source_ids, expires_at, data)
values ($1,$2,$3,$4);

-- name: TrimExplorationResults :exec
with ranked as (
    select h.id, sum(h.bytes) over (order by h.finished_at desc, h.id desc) as used
    from exploration_history h join exploration_results r on r.execution_id=h.id
    where h.owner_id=sqlc.arg(owner_id) and r.expires_at>now()
)
delete from exploration_results r using ranked
where ranked.id=r.execution_id and ranked.used>sqlc.arg(budget)::bigint;

-- name: ExpireExplorationResults :exec
delete from exploration_results where expires_at<=now();

-- name: SearchExplorationHistory :many
select h.*, (r.execution_id is not null and can_read_exploration_sources(r.source_ids,h.owner_id))::boolean as available
from exploration_history h
left join exploration_results r on r.execution_id=h.id and r.expires_at>now()
where h.owner_id=sqlc.arg(owner_id) and (
    strpos(lower(h.sql_text),lower(sqlc.arg(q)::text))>0 or
    strpos(lower(h.connection_name),lower(sqlc.arg(q)::text))>0 or
    strpos(lower(h.schema_name),lower(sqlc.arg(q)::text))>0 or
    strpos(lower(h.table_name),lower(sqlc.arg(q)::text))>0)
order by h.finished_at desc, h.id desc
limit 100;

-- name: GetExplorationResult :one
select r.data
from exploration_results r join exploration_history h on h.id=r.execution_id
where h.owner_id=sqlc.arg(owner_id) and r.execution_id=sqlc.arg(execution_id)
    and r.expires_at>now() and can_read_exploration_sources(r.source_ids,h.owner_id);

-- name: CanReadExplorationSources :one
select can_read_exploration_sources(sqlc.arg(source_ids)::uuid[], sqlc.arg(owner_id)::uuid)::boolean;
