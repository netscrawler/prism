-- name: InsertRunNodeTelemetry :exec
insert into run_node_telemetry (
    run_id, node_id, component, state, started_at, duration_ms, tables, artifacts, code, message, failed_format, missing_column
)
select sqlc.arg(run_id)::uuid, node_id, component, state, started_at, duration_ms,
       coalesce(tables, '[]'::jsonb), coalesce(artifacts, '[]'::jsonb), code, message, failed_format, missing_column
from jsonb_to_recordset(sqlc.arg(nodes)::jsonb) as node (
    node_id text, component text, state text, started_at timestamptz, duration_ms bigint,
    tables jsonb, artifacts jsonb, code text, message text, failed_format text, missing_column text
);

-- name: ListRunNodeTelemetry :many
select run_id, node_id, component, state, started_at, duration_ms, tables, artifacts, code, message, failed_format, missing_column
from run_node_telemetry
where run_id = any(sqlc.arg(run_ids)::uuid[])
order by run_id, node_id;
