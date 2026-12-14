create table reports (
    id               uuid primary key,
    name             text not null unique,
    dsl              json not null,
    active           boolean not null default false,
    archived         boolean not null default false,
    revision         bigint not null default 1,
    updated_at       timestamptz not null default now(),
    updated_by_id    uuid,
    updated_by_login text not null default 'ctl'
);

create table report_recipients (
    report_id    uuid not null references reports(id) on delete cascade,
    recipient_id int not null references recipients(id),
    primary key (report_id, recipient_id)
);

create table report_crons (
    report_id uuid not null references reports(id) on delete cascade,
    cron_id   int not null references crons(id) on delete cascade,
    primary key (report_id, cron_id)
);

create table public_reports (
    id         serial primary key,
    public_id  uuid unique not null,
    report_id  uuid not null references reports(id) on delete cascade,
    created_at timestamptz not null default now(),
    expires_at timestamptz
);
