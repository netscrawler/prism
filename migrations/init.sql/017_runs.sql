begin;

create table runs (
    id              uuid        primary key,
    kind            text        not null check (kind in ('cron', 'manual', 'test', 'web', 'lk', 'public', 'cleanup', 'preview', 'view')),
    state           text        not null check (state in ('queued', 'running', 'succeeded', 'skipped', 'partial', 'failed', 'interrupted', 'cancelled')),
    report_id       uuid,
    report_name     text,
    report_revision bigint,
    author_id       uuid,
    author_login    text,
    cron_id         int,
    event_type      int,
    scheduled_at    timestamptz,
    created_at      timestamptz not null default now(),
    started_at      timestamptz,
    finished_at     timestamptz,
    deadline_at     timestamptz,
    error_code      text,
    error_message   text,
    skip_reason     text,
    snapshot        jsonb,
    data_hash       text,
    check (kind not in ('cron', 'manual') or report_id is not null)
);

create index runs_state_created_id on runs (state, created_at, id);

create unique index runs_one_active_production_per_report on runs (report_id)
    where state in ('queued', 'running') and kind in ('cron', 'manual');

create index runs_report_created on runs (report_id, created_at desc, id desc);

drop table run_node_telemetry;
drop table report_runs;

create table run_node_telemetry (
    run_id      uuid        not null references runs (id) on delete cascade,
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

commit;
