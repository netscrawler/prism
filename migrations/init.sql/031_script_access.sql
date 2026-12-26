begin;

create table script_access (
    script_id int primary key references lua_scripts(id) on delete cascade,
    creator_id uuid,
    owner_id uuid references accounts(id) on delete set null,
    owner_mask int not null default 7 check (owner_mask in (5,7)),
    group_mask int not null default 0 check (group_mask between 0 and 7),
    everyone_mask int not null default 0 check (everyone_mask between 0 and 7),
    revision bigint not null default 1 check (revision > 0)
);

create table script_access_groups (
    script_id int not null references script_access(script_id) on delete cascade,
    group_id uuid not null references access_groups(id) on delete cascade,
    primary key (script_id,group_id)
);

-- Совпадение имени без единственного подтверждённого создания недостаточно.
insert into script_access(script_id, creator_id, owner_id)
select s.id, a.id, a.id
from lua_scripts s
join script_versions v on v.script_id=s.id and v.version=1
join accounts a on a.id=v.author_id and a.role in ('admin','editor') and not a.disabled and not a.ad_denied
join audit_events e on e.object_type='script' and e.object_key=s.name
    and e.action='script.create' and e.result='success'
group by s.id, a.id
having count(*)=1 and bool_and(e.actor_id is not distinct from a.id and e.method in ('session','token'));

-- Просмотр 1, использование 2, изменение 4.
create function object_permissions(int, int, int, boolean, boolean, int)
returns int language sql immutable as $$
    select ($3 | case when $4 then $1 else 0 end | case when $5 then $2 else 0 end) & $6
$$;

create function script_permissions(int, uuid)
returns int language sql stable as $$
    select coalesce((
        select object_permissions(p.owner_mask, p.group_mask, p.everyone_mask,
            p.owner_id=a.id, exists (
                select from script_access_groups g join account_groups m using(group_id)
                where g.script_id=p.script_id and m.account_id=a.id
            ), case when a.role in ('admin','editor') then 7 else 0 end)
        from script_access p join accounts a on a.id=$2
        where p.script_id=$1 and p.owner_id is not null and not a.disabled and not a.ad_denied
    ),0)
$$;

commit;
