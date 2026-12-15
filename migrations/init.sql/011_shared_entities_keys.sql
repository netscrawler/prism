begin;

-- 005_shared_entities.sql already guarantees uniqueness of (chat_id, ch_type).
alter table chats add column revision bigint not null default 1;
alter table recipients add column revision bigint not null default 1;
alter table crons add column revision bigint not null default 1;

-- Existing rows receive stable UUIDs without requiring a PostgreSQL extension.
alter table chats add column public_id uuid;
update chats set public_id = md5('chats:' || id::text)::uuid;
alter table chats alter column public_id set not null, add unique (public_id);
alter table recipients add column public_id uuid;
update recipients set public_id = md5('recipients:' || id::text)::uuid;
alter table recipients alter column public_id set not null, add unique (public_id);
alter table crons add column public_id uuid;
update crons set public_id = md5('crons:' || id::text)::uuid;
alter table crons alter column public_id set not null, add unique (public_id);

commit;
