begin;

create table exploration_comments (
    id uuid primary key,
    exploration_id uuid not null,
    version bigint not null,
    tab_id text not null,
    step_id text not null,
    text text not null,
    author_id uuid references accounts(id) on delete set null,
    created_at timestamptz not null default clock_timestamp(),
    foreign key (exploration_id, version) references exploration_versions(exploration_id, version) on delete cascade
);

create index exploration_comments_version_idx on exploration_comments(exploration_id, version, created_at, id);

commit;
