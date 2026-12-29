begin;

create table exploration_limits (
    singleton boolean primary key default true check (singleton),
    limits jsonb not null,
    revision bigint not null default 1
);

insert into exploration_limits (limits) values ('{
    "query_seconds": 300, "parallel_queries": 2, "memory_bytes": 536870912,
    "temp_bytes": 1073741824, "file_bytes": 104857600, "rows": 100000,
    "retention_seconds": 86400, "sessions": 2
}');

create table exploration_limit_overrides (
    group_id uuid unique references access_groups(id) on delete cascade,
    account_id uuid unique references accounts(id) on delete cascade,
    limits jsonb not null,
    check ((group_id is null) <> (account_id is null))
);

commit;
