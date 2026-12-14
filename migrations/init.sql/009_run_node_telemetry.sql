create table run_node_telemetry (
    run_id      bigint      not null references report_runs (id) on delete cascade,
    node_id     text        not null,
    component   text        not null,
    state       text        not null check (state in ('succeeded', 'failed', 'warned', 'skipped', 'pruned', 'cancelled')),
    started_at  timestamptz,
    duration_ms bigint      not null check (duration_ms >= 0),
    tables      jsonb       not null,
    artifacts   jsonb       not null,
    code        text,
    message     text,
    primary key (run_id, node_id)
);
