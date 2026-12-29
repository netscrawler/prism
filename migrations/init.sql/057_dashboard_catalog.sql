begin;

create table dashboards (
    id          uuid primary key,
    owner_id    uuid references accounts(id) on delete set null,
    name        text not null,
    description text not null,
    draft       json not null,
    revision    bigint not null default 1,
    archived    boolean not null default false
);

create type dashboard_level as enum ('view', 'export', 'edit', 'publish', 'manage');

-- Оба адресата NULL означают назначение всем вошедшим.
create table dashboard_grants (
    dashboard_id uuid not null references dashboards(id) on delete cascade,
    account_id uuid references accounts(id) on delete cascade,
    group_id uuid references access_groups(id) on delete cascade,
    level dashboard_level not null,
    check (account_id is null or group_id is null),
    unique (dashboard_id, account_id),
    unique (dashboard_id, group_id)
);
create unique index dashboard_grants_everyone on dashboard_grants(dashboard_id)
    where account_id is null and group_id is null;

create function dashboard_permission(uuid, uuid) returns text language sql stable as $$
    select case when a.role='admin' then 'manage'
                when a.role='viewer' and p.level > 'export' then 'export'
                else p.level::text end
    from dashboards d join accounts a on a.id=$2
    cross join lateral (
        select case when d.owner_id=a.id then 'manage'::dashboard_level else max(g.level) end as level
        from dashboard_grants g
        where g.dashboard_id=d.id and (
            (g.account_id is null and g.group_id is null) or g.account_id=a.id
            or g.group_id in (select group_id from account_groups where account_id=a.id)
        )
    ) p
    where d.id=$1 and not d.archived and not a.disabled and not a.ad_denied
$$;

-- Каскадное удаление назначений тоже меняет представление /access и его ETag.
create function bump_dashboard_access() returns trigger language plpgsql as $$
begin
    if tg_table_name = 'accounts' then
        update dashboards set revision=revision+1 where owner_id=old.id
            or id in (select dashboard_id from dashboard_grants where account_id=old.id);
    else
        update dashboards set revision=revision+1
            where id in (select dashboard_id from dashboard_grants where group_id=old.id);
    end if;
    return old;
end
$$;
create trigger dashboard_account_delete before delete on accounts
    for each row execute procedure bump_dashboard_access();
create trigger dashboard_group_delete before delete on access_groups
    for each row execute procedure bump_dashboard_access();

commit;
