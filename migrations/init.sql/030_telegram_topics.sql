begin;

-- Состояние может прийти до первого известного имени.
-- Порядок каждого поля задаёт пара [message.date, update_id].
create table telegram_topics (
    chat_id integer not null references chats(id) on delete cascade,
    thread_id integer not null check (thread_id > 0),
    name text not null default '',
    closed boolean not null default false,
    name_order bigint[] not null default '{}',
    state_order bigint[] not null default '{}',
    primary key (chat_id, thread_id)
);

-- Ключ должен пережить удаление чата и потерю ответа Telegram.
create table telegram_topic_requests (
    actor_id uuid not null,
    request_key text not null,
    chat_public_id uuid not null,
    name text not null,
    thread_id integer check (thread_id > 0),
    rejected boolean not null default false check (not rejected or thread_id is null),
    primary key (actor_id, request_key)
);

commit;
