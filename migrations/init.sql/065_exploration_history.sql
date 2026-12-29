begin;

create table exploration_history (
    id uuid primary key,
    owner_id uuid not null references accounts(id) on delete cascade,
    started_at timestamptz not null,
    finished_at timestamptz not null,
    duration_ms bigint not null,
    kind text not null,
    connection_name text not null,
    schema_name text not null,
    table_name text not null,
    row_limit bigint not null,
    status text not null,
    error_code text not null,
    row_count bigint not null,
    bytes bigint not null
);

create index exploration_history_owner_idx on exploration_history(owner_id, finished_at desc, id desc);

create table exploration_results (
    execution_id uuid primary key references exploration_history(id) on delete cascade,
    source_id uuid not null,
    expires_at timestamptz not null,
    data bytea not null
);

create index exploration_results_expiry_idx on exploration_results(expires_at);

commit;
