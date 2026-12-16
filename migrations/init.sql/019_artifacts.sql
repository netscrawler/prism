begin;

-- Artifact cleanup owns the metadata until it can remove the file and release its quota.
create table artifacts (
    id           uuid        primary key,
    run_id       uuid        not null,
    export_node  text        not null,
    format       text        not null,
    name         text        not null,
    content_type text        not null,
    size_bytes   bigint      not null check (size_bytes >= 0),
    expires_at   timestamptz not null
);

create index artifacts_run_id on artifacts (run_id);
create index artifacts_expires_at on artifacts (expires_at);

create table storage_usage (
    id         int    primary key check (id = 1),
    used_bytes bigint not null check (used_bytes >= 0)
);

insert into storage_usage (id, used_bytes) values (1, 0);

commit;
