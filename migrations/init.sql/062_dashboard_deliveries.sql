begin;

create table dashboard_deliveries (
    dashboard_id uuid not null references dashboards(id) on delete cascade,
    account_id uuid not null references accounts(id) on delete cascade,
    cron_id uuid not null references crons(public_id) on delete restrict,
    recipient_id uuid not null references recipients(public_id) on delete restrict,
    snapshot json not null,
    revision uuid not null unique,
    created_at timestamptz not null default clock_timestamp(),
    last_tick timestamptz,
    primary key (dashboard_id, account_id)
);

commit;
