begin;

-- Импортированные скрипты без подтверждённого автора доступны администратору.
insert into script_access(script_id)
select id from lua_scripts on conflict do nothing;

create or replace function script_permissions(int, uuid)
returns int language sql stable as $$
    select coalesce((
        select case when a.role='admin' then 7
                    when p.owner_id is not null and a.role='editor' then
                        object_permissions(p.owner_mask, p.group_mask, p.everyone_mask,
                            p.owner_id=a.id, exists (
                                select from script_access_groups g join account_groups m using(group_id)
                                where g.script_id=p.script_id and m.account_id=a.id
                            ), 7)
                    else 0 end
        from script_access p join accounts a on a.id=$2
        where p.script_id=$1 and not a.disabled and not a.ad_denied
    ),0)
$$;

create function script_manager(uuid, uuid)
returns boolean language sql stable as $$
    select $1 is not distinct from $2 or exists (
        select from accounts where id=$2 and role='admin' and not disabled and not ad_denied
    )
$$;

commit;
