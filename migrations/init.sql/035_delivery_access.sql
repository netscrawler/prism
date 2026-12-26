begin;

create table delivery_version_key (
    singleton boolean primary key default true check(singleton),
    secret bytea not null check(octet_length(secret)=32)
);

create table delivery_access (
    id uuid primary key,
    resource text not null check(resource in ('recipient','chat','cron','alert_rule')),
    creator_id uuid,
    owner_id uuid references accounts(id) on delete set null,
    owner_mask int not null default 7 check(owner_mask in (5,7)),
    group_mask int not null default 0 check(group_mask between 0 and 7),
    everyone_mask int not null default 0 check(everyone_mask between 0 and 7),
    revision bigint not null default 1
);

create table delivery_access_groups (
    delivery_id uuid not null references delivery_access(id) on delete cascade,
    group_id uuid not null references access_groups(id) on delete cascade,
    primary key(delivery_id,group_id)
);

insert into delivery_access(id,resource)
select public_id,'recipient' from recipients
union all select public_id,'chat' from chats
union all select public_id,'cron' from crons
union all select id,'alert_rule' from alert_rules;

create function register_delivery() returns trigger language plpgsql as $$
begin
    if TG_OP='INSERT' then
        insert into delivery_access(id,resource) values ((to_jsonb(new)->>TG_ARGV[1])::uuid,TG_ARGV[0]);
    else
        delete from delivery_access where id=(to_jsonb(old)->>TG_ARGV[1])::uuid;
    end if;
    return null;
end
$$;

create trigger register_recipient after insert or delete on recipients
for each row execute procedure register_delivery('recipient','public_id');
create trigger register_chat after insert or delete on chats
for each row execute procedure register_delivery('chat','public_id');
create trigger register_cron after insert or delete on crons
for each row execute procedure register_delivery('cron','public_id');
create trigger register_rule after insert or delete on alert_rules
for each row execute procedure register_delivery('alert_rule','id');

create function delivery_permissions(uuid,uuid) returns int language sql stable as $$
    select coalesce((
        select case when a.role='admin' then 7
                    when p.owner_id is not null and a.role='editor' then
                        object_permissions(p.owner_mask,p.group_mask,p.everyone_mask,
                            p.owner_id=a.id, exists (
                                select from delivery_access_groups g join account_groups m using(group_id)
                                where g.delivery_id=p.id and m.account_id=a.id
                            ),case when 'manage_delivery'=any(a.permissions) then 7 else 3 end)
                    else 0 end
        from delivery_access p join accounts a on a.id=$2
        where p.id=$1 and not a.disabled and not a.ad_denied
    ),0)
$$;

create function delivery_manager(uuid,uuid) returns boolean language sql stable as $$
    select exists(select from delivery_access p where p.id=$1
        and script_manager(p.owner_id,$2) and (delivery_permissions($1,$2)&5)=5)
$$;

create function delivery_scope_visible(text,uuid[],uuid) returns boolean language sql stable as $$
    select exists(select from accounts where id=$3 and role='admin' and not disabled and not ad_denied)
        or case $1 when 'groups' then not exists(
            select from report_alert_groups g where g.group_id=any($2)
                and not alert_scope_visible('reports',array[g.report_id],$3))
        when 'reports' then alert_scope_visible($1,$2,$3)
        else false end
$$;

commit;
