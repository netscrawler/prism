create table report_runs (
    id          bigserial primary key,
    report_name text        not null,
    kind        text        not null, -- cron | manual | lk | test
    status      text        not null, -- success | skipped | failed | partial
    reason      text,                 -- для skipped: evaluate (позже duplicate)
    error       text,
    chat_id     bigint,               -- для lk/test: чат запросившего
    started_at  timestamptz not null,
    finished_at timestamptz not null
);
create index report_runs_name_started on report_runs (report_name, started_at desc);
create index report_runs_started on report_runs (started_at);

alter table report_runs add column data_hash text;
create index report_runs_last_success on report_runs (report_name, started_at desc)
    where status = 'success' and kind in ('cron', 'manual');

create table sent_messages
(
    id          serial primary key,
    chat_id     bigint      not null,
    thread_id   int         not null default 0,
    message_id  bigint      not null,
    title       text        not null,
    sent_at     timestamptz not null default now(),
    deleted     bool        not null default false,
    report_name text        not null
);
alter table sent_messages add column message_id_str varchar(250);
alter table sent_messages add column ch_type varchar(250) not null default 'tg';
