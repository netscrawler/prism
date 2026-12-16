begin;

-- Version retention owns file cleanup independently of the run journal.
create table dashboard_versions (
    report_id     uuid        not null,
    node_id       text        not null,
    run_id        uuid        not null,
    created_at    timestamptz not null default now(),
    period        jsonb,
    params        jsonb       not null,
    html_path     text        not null,
    size_bytes    bigint      not null check (size_bytes >= 0),
    script_hashes text[]      not null,
    click_map     jsonb       not null,
    defaults      boolean     not null,
    primary key (report_id, node_id, run_id)
);

create index dashboard_versions_report_node_created
    on dashboard_versions (report_id, node_id, created_at desc, run_id desc);

commit;
