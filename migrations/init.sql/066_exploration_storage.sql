begin;

create table exploration_drafts (
    account_id uuid primary key references accounts(id) on delete cascade,
    revision bigint not null,
    document json not null
);

create table explorations (
    id uuid primary key,
    owner_id uuid not null,
    revision bigint not null default 1,
    version bigint not null default 1
);

create table exploration_versions (
    exploration_id uuid not null references explorations(id) on delete cascade,
    version bigint not null,
    name text not null,
    document json not null,
    author_id uuid references accounts(id) on delete set null,
    created_at timestamptz not null default clock_timestamp(),
    primary key (exploration_id, version)
);

create type exploration_level as enum ('view', 'execute', 'edit', 'manage');
create table exploration_grants (
    exploration_id uuid not null references explorations(id) on delete cascade,
    account_id uuid references accounts(id) on delete cascade,
    group_id uuid references access_groups(id) on delete cascade,
    level exploration_level not null,
    check ((account_id is null) <> (group_id is null)),
    unique (exploration_id, account_id),
    unique (exploration_id, group_id)
);

create function exploration_permission(uuid, uuid) returns exploration_level language sql stable as $$
    select case when e.owner_id=a.id then 'manage'
                else (select max(g.level) from exploration_grants g
                      where g.exploration_id=e.id and (g.account_id=a.id or
                        g.group_id in (select group_id from account_groups where account_id=a.id))) end
    from explorations e join accounts a on a.id=$2
    where e.id=$1 and not a.disabled and not a.ad_denied
$$;

create function bump_exploration_access() returns trigger language plpgsql as $$
begin
    update explorations set revision=revision+1 where id in (
        select exploration_id from exploration_grants
        where (tg_table_name='accounts' and account_id=old.id)
           or (tg_table_name='access_groups' and group_id=old.id)
    );
    return old;
end
$$;
create trigger exploration_account_delete before delete on accounts
    for each row execute procedure bump_exploration_access();
create trigger exploration_group_delete before delete on access_groups
    for each row execute procedure bump_exploration_access();

commit;
