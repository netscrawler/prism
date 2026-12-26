\set ON_ERROR_STOP on
begin;

-- STRICT прерывает операцию при неизвестном объекте или недоступном получателе.
select set_config('prism.script_id', :'script_id', true), set_config('prism.owner_id', :'owner_id', true);

do $$
declare
    target lua_scripts%rowtype;
    new_owner uuid;
    old_owner uuid;
begin
    select id into strict new_owner from accounts
    where id=current_setting('prism.owner_id')::uuid and role in ('admin','editor')
        and not disabled and not ad_denied for share;
    select * into strict target from lua_scripts
    where public_id=current_setting('prism.script_id')::uuid for update;
    select owner_id into old_owner from script_access where script_id=target.id for update;
    if old_owner is not null then
        raise exception 'Script already has an owner';
    end if;
    insert into script_access(script_id,owner_id) values (target.id,new_owner)
    on conflict (script_id) do update set owner_id=excluded.owner_id, owner_mask=7,
        group_mask=0, everyone_mask=0, revision=script_access.revision+1;
    delete from script_access_groups where script_id=target.id;
    insert into audit_events(actor_login,method,action,object_type,object_key,result,details)
    values (session_user,'ctl','script.recover','script',target.name,'success',
            jsonb_build_object('owner_id',new_owner,'script_id',target.public_id));
end $$;
commit;
