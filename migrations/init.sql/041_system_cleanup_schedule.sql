begin;

lock table crons in access exclusive mode;

do $$
declare
    reserved_name constant text := 'Очистка сообщений';
    new_name text;
    suffix integer := 2;
begin
    if exists (select from pg_constraint where conrelid='crons'::regclass and conname='crons_system_cleanup') then
        return;
    end if;

    if exists (select from crons where event_type=0 and name=reserved_name) then
        new_name := reserved_name || ' ' || suffix;
        while exists (select from crons where name=new_name) loop
            suffix := suffix + 1;
            new_name := reserved_name || ' ' || suffix;
        end loop;
    end if;

    -- Resolve names before removing old cleanups. Only the current DSL changes.
    with rewritten as (
        select r.id, coalesce(json_agg(case when c.name=reserved_name then new_name else entry.name end
                                       order by entry.pos) filter (where c.event_type is distinct from 1), '[]') as names
        from reports r
        cross join lateral json_array_elements_text(nullif((report_dsl_for_queries(r.dsl)->'crons')::text, 'null')::json)
            with ordinality as entry(name,pos)
        left join crons c on c.name=entry.name
        group by r.id
        having bool_or(c.event_type=1 or c.name=reserved_name)
    )
    update reports r
    set dsl=(
        -- Escape the prefix reversibly: json_each rejects \u0000 even inside x-ui.
        select json_object_agg(key, case when key='crons' then rewritten.names
                                         else replace(value::text, '\u0001', '\u000')::json end)
        from json_each(replace(r.dsl::text, '\u000', '\u0001')::json)
    ), revision=revision+1, updated_at=now()
    from rewritten where r.id=rewritten.id;

    update crons set name=new_name, revision=revision+1 where name=reserved_name and event_type=0;
    delete from crons where event_type=1;

    -- The existing unique name constraint also limits cleanup to one row.
    alter table crons add constraint crons_system_cleanup check (
        (event_type=0 and name<>'Очистка сообщений') or
        (event_type=1 and name='Очистка сообщений' and is_active and cron='0 * * * *')
    );
end
$$;

insert into crons(public_id, name, cron, is_active, event_type)
select md5('prism:system-cleanup')::uuid, 'Очистка сообщений', '0 * * * *', true, 1
where not exists (select from crons where event_type=1);

-- The delivery registration trigger grants admins access to all registered objects.
delete from delivery_access where id in (select public_id from crons where event_type=1);

commit;
