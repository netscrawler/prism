begin;

alter table runs add column view_cancel_requested_at timestamptz;

create index runs_active_view_author on runs (author_id)
    where kind = 'view' and state in ('queued', 'running');

create table live_results (
    id            uuid        primary key,
    live_key      bytea       not null check (octet_length(live_key) = 32),
    run_id        uuid        not null unique,
    report_id     uuid        not null,
    revision      bigint      not null,
    node_id       text        not null,
    artifact_id   uuid,
    script_hashes text[],
    click_map     jsonb,
    state         text        not null check (state in ('running', 'succeeded', 'failed')),
    created_at    timestamptz not null default now(),
    expires_at    timestamptz not null
);

create index live_results_expiry on live_results (expires_at);
create unique index live_results_active on live_results (live_key) where state = 'running';
create index live_results_success on live_results (live_key, created_at desc) where state = 'succeeded';

commit;
