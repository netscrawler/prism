create table datasets (
    id          uuid primary key,
    owner_id    uuid references accounts(id) on delete set null,
    name        text not null,
    description text not null,
    draft       json not null,
    revision    bigint not null default 1
);
