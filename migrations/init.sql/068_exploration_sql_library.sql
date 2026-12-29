begin;

alter table exploration_history add column exploration_id uuid;

create table exploration_sql_library (
    id bigserial primary key,
    owner_id uuid not null references accounts(id) on delete cascade,
    entry jsonb not null
);

create index exploration_sql_library_owner_idx on exploration_sql_library(owner_id, id desc);

commit;
