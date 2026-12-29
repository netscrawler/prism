begin;

create table library_panels (
    id uuid primary key,
    owner_id uuid references accounts(id) on delete set null,
    revision bigint not null default 1,
    version bigint not null default 1
);

create table library_panel_versions (
    panel_id uuid not null references library_panels(id) on delete cascade,
    version bigint not null check (version > 0),
    name text not null,
    panel json not null,
    created_by uuid not null,
    created_at timestamptz not null default clock_timestamp(),
    primary key (panel_id, version)
);

create table library_panel_grants (
    panel_id uuid not null references library_panels(id) on delete cascade,
    account_id uuid references accounts(id) on delete cascade,
    group_id uuid references access_groups(id) on delete cascade,
    level dashboard_level not null,
    check (account_id is null or group_id is null),
    unique (panel_id, account_id),
    unique (panel_id, group_id)
);
create unique index library_panel_grants_everyone on library_panel_grants(panel_id)
    where account_id is null and group_id is null;

-- Даже при праве view библиотека содержит граф. Зритель получает только результат дашборда.
create function library_panel_permission(uuid, uuid) returns text language sql stable as $$
    select case when a.role='admin' or p.owner_id=a.id then 'manage'
                else (select max(g.level)::text from library_panel_grants g
                      where g.panel_id=p.id and (
                          (g.account_id is null and g.group_id is null) or g.account_id=a.id
                          or g.group_id in (select group_id from account_groups where account_id=a.id)
                      )) end
    from library_panels p join accounts a on a.id=$2
    where p.id=$1 and a.role in ('admin','editor') and not a.disabled and not a.ad_denied
$$;

create function bump_library_panel_access() returns trigger language plpgsql as $$
begin
    if tg_table_name = 'accounts' then
        update library_panels set revision=revision+1 where owner_id=old.id
            or id in (select panel_id from library_panel_grants where account_id=old.id);
    else
        update library_panels set revision=revision+1
            where id in (select panel_id from library_panel_grants where group_id=old.id);
    end if;
    return old;
end
$$;
create trigger library_panel_account_delete before delete on accounts
    for each row execute procedure bump_library_panel_access();
create trigger library_panel_group_delete before delete on access_groups
    for each row execute procedure bump_library_panel_access();

commit;
