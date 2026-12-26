begin;

-- После удаления остаётся только резерв имени и идентификатора.
create table source_access (
    id uuid primary key,
    resource text not null check (resource in ('connection','secret')),
    name text collate "C" not null,
    retired boolean not null default false,
    creator_id uuid,
    owner_id uuid references accounts(id) on delete set null,
    owner_mask int not null default 7 check (owner_mask in (5,7)),
    group_mask int not null default 0 check (group_mask between 0 and 7),
    everyone_mask int not null default 0 check (everyone_mask between 0 and 7),
    revision bigint not null default 1,
    unique(resource,name)
);

create table source_access_groups (
    source_id uuid not null references source_access(id) on delete cascade,
    group_id uuid not null references access_groups(id) on delete cascade,
    primary key(source_id,group_id)
);

insert into source_access(id,resource,name)
select id,'connection',name from connections
union all select id,'secret',name from secrets;

create function register_source() returns trigger language plpgsql as $$
begin
    if TG_OP='INSERT' then
        insert into source_access(id,resource,name,creator_id,owner_id)
        values (new.id,TG_ARGV[0],new.name,new.updated_by_id,new.updated_by_id);
    else
        delete from source_access_groups where source_id=old.id;
        update source_access set retired=true, creator_id=null, owner_id=null,
            group_mask=0, everyone_mask=0 where id=old.id;
    end if;
    return null;
end
$$;

create trigger register_connection after insert or delete on connections
for each row execute procedure register_source('connection');
create trigger register_secret after insert or delete on secrets
for each row execute procedure register_source('secret');

create function source_permissions(uuid, uuid)
returns int language sql stable as $$
    select coalesce((
        select case when a.role='admin' then 7
                    when p.owner_id is not null and a.role='editor' then
                        object_permissions(p.owner_mask, p.group_mask, p.everyone_mask,
                            p.owner_id=a.id, exists (
                                select from source_access_groups g join account_groups m using(group_id)
                                where g.source_id=p.id and m.account_id=a.id
                            ), 7)
                    else 0 end
        from source_access p join accounts a on a.id=$2
        where p.id=$1 and not p.retired and not a.disabled and not a.ad_denied
    ),0)
$$;
commit;
