begin;

create table idempotency_keys (
    account_id  uuid        not null references accounts(id) on delete cascade,
    key         text        not null,
    fingerprint bytea       not null,
    run_id      uuid        not null references runs(id) on delete cascade,
    created_at  timestamptz not null default now(),
    primary key (account_id, key)
);

create unique index runs_one_active_per_author_report on runs (author_id, report_id)
    where state in ('queued', 'running') and kind in ('web', 'test', 'manual', 'lk');

create table dedup_state (
    report_id  uuid        primary key references reports(id) on delete cascade,
    hash       text        not null,
    updated_at timestamptz not null default now()
);

insert into dedup_state (report_id, hash, updated_at)
select report_id, data_hash, coalesce(finished_at, started_at, created_at)
from (
    select distinct on (j.report_id) j.report_id, j.data_hash, j.finished_at, j.started_at, j.created_at
    from runs j join reports r on r.id = j.report_id
    where j.state = 'succeeded' and j.kind in ('cron', 'manual')
    order by j.report_id, j.started_at desc nulls last, j.id desc
) latest
where data_hash is not null and data_hash <> '';

commit;
