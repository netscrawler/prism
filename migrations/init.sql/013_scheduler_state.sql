begin;

create table scheduler_state (
    singleton        boolean     primary key default true check (singleton),
    desired_revision bigint      not null default 1,
    applied_revision bigint      not null default 0,
    state            text        not null default 'pending' check (state in ('pending', 'applied', 'error')),
    error_code       text,
    updated_at       timestamptz not null default now(),
    check (applied_revision >= 0 and applied_revision <= desired_revision)
);

insert into scheduler_state default values;

create table cron_ticks (
    report_id    uuid,
    cron_id      int         not null,
    scheduled_at timestamptz not null,
    event_type   int         not null,
    skip_reason  text        check (skip_reason in ('busy', 'queue_full'))
);

create unique index cron_ticks_report on cron_ticks (report_id, cron_id, scheduled_at, event_type)
    where report_id is not null;
create unique index cron_ticks_cleanup on cron_ticks (cron_id, scheduled_at, event_type)
    where report_id is null;

commit;
