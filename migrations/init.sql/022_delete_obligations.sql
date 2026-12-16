begin;

create table delete_obligations (
    id              uuid        primary key,
    channel         text        not null check (channel in ('tg', 'max')),
    chat_id         bigint      not null,
    thread_id       integer     not null,
    message_id      text        not null,
    due_at          timestamptz not null,
    state           text        not null default 'pending' check (state in ('pending', 'done', 'failed')),
    attempts        integer     not null default 0,
    last_attempt_at timestamptz,
    first_failed_at timestamptz,
    source_run_id   uuid        not null,
    unique (source_run_id, channel, chat_id, message_id)
);

create index delete_obligations_due on delete_obligations (due_at, id) where state = 'pending';

drop table sent_messages;

commit;
