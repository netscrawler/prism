create table chats (
    id          serial primary key,
    chat_id     bigint not null,
    title       varchar(255),
    type        varchar(50) not null,
    description text,
    is_active   boolean not null default true,
    ch_type     varchar(50) not null default 'tg',
    unique (chat_id, ch_type)
);

create table email_templates
(
    id      serial PRIMARY KEY,
    dest    text[] NOT NULL,
    copy    text[],
    subject text   NOT NULL,
    body    text
);

create table recipients
(
    id          serial PRIMARY KEY,
    name        text not null,
    config      jsonb DEFAULT '{}',
    remote_path text,
    chat_id     int,
    thread_id   int,
    email_id    int,
    type        text,
    CONSTRAINT fk_recipient_chat FOREIGN KEY (chat_id) REFERENCES chats (id) ON DELETE RESTRICT,
    CONSTRAINT fk_recipient_email FOREIGN KEY (email_id) REFERENCES email_templates (id) ON DELETE RESTRICT
);

CREATE TABLE crons
(
    id          SERIAL PRIMARY KEY,
    cron        TEXT NOT NULL,
    name        TEXT NOT NULL UNIQUE,
    description TEXT,
    is_active   bool NOT NULL DEFAULT FALSE
);

alter table recipients add column need_delete_after_end_of_day bool default false;
alter table recipients add constraint recipients_name_key unique (name);
alter table crons add column event_type int not null default 0;
