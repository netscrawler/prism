begin;

create type dataset_level as enum ('use', 'view', 'edit', 'manage');

-- Оба адресата NULL означают назначение всем вошедшим.
create table dataset_grants (
    dataset_id uuid not null references datasets(id) on delete cascade,
    account_id uuid references accounts(id) on delete cascade,
    group_id uuid references access_groups(id) on delete cascade,
    level dataset_level not null,
    check (account_id is null or group_id is null),
    unique (dataset_id, account_id),
    unique (dataset_id, group_id)
);
create unique index dataset_grants_everyone on dataset_grants(dataset_id)
    where account_id is null and group_id is null;

create function dataset_permission(uuid, uuid) returns text language sql stable as $$
    select case when a.role='admin' then 'manage'
                when a.role='viewer' and p.level > 'view' then 'view'
                else p.level::text end
    from datasets d join accounts a on a.id=$2
    cross join lateral (
        select case when d.owner_id=a.id then 'manage'::dataset_level else max(g.level) end as level
        from dataset_grants g
        where g.dataset_id=d.id and (
            (g.account_id is null and g.group_id is null) or g.account_id=a.id
            or g.group_id in (select group_id from account_groups where account_id=a.id)
        )
    ) p
    where d.id=$1 and not a.disabled and not a.ad_denied
$$;

-- Каскадное удаление назначений тоже меняет представление /access и его ETag.
create function bump_dataset_access() returns trigger language plpgsql as $$
begin
    if tg_table_name = 'accounts' then
        update datasets set revision=revision+1 where owner_id=old.id
            or id in (select dataset_id from dataset_grants where account_id=old.id);
    else
        update datasets set revision=revision+1
            where id in (select dataset_id from dataset_grants where group_id=old.id);
    end if;
    return old;
end
$$;
create trigger dataset_account_delete before delete on accounts
    for each row execute procedure bump_dataset_access();
create trigger dataset_group_delete before delete on access_groups
    for each row execute procedure bump_dataset_access();

commit;
