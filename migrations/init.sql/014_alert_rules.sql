begin;

create table alert_rules (
    id               uuid primary key,
    name             text not null unique,
    enabled          boolean not null default true,
    scope_kind       text not null check (scope_kind in ('all', 'reports', 'groups')),
    scope_ids        uuid[] not null default '{}',
    events           text[] not null check (events <@ array['failed', 'partial', 'interrupted', 'recovered']),
    recipient_id     int not null references recipients (id) on delete restrict,
    cooldown_minutes int not null default 15 check (cooldown_minutes between 1 and 1440),
    revision         bigint not null default 1
);

create index alert_rules_recipient_idx on alert_rules (recipient_id);

create table alert_state (
    rule_id      uuid not null references alert_rules (id) on delete cascade,
    report_id    uuid not null references reports (id) on delete cascade,
    event        text not null check (event in ('failed', 'partial', 'interrupted', 'recovered')),
    last_sent_at timestamptz not null,
    primary key (rule_id, report_id, event)
);

create index alert_state_report_idx on alert_state (report_id);

create table report_last_outcome (
    report_id uuid primary key references reports (id) on delete cascade,
    outcome   text not null
);

insert into report_last_outcome (report_id, outcome)
select r.id, previous.status
from reports r
cross join lateral (
    select status
    from report_runs
    where report_name = r.name and kind in ('cron', 'manual')
      and status in ('success', 'failed', 'partial', 'interrupted')
    order by finished_at desc, id desc
    limit 1
) previous;

commit;
