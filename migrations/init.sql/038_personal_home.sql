begin;

create sequence home_visit_seq;

create table home_items (
    account_id uuid not null references accounts(id) on delete cascade,
    report_id uuid not null references reports(id) on delete cascade,
    node_id text not null,
    visit bigint,
    pinned boolean not null default false,
    primary key (account_id, report_id, node_id)
);

-- Пустой node_id обозначает отчёт. Для выхода проверяем просмотр без привязки к автору запуска.
create function home_target(uuid, uuid, text)
returns table(title text, report_title text) language sql stable as $$
    select coalesce(nullif(n.node->'properties'->>'title',''), nullif(d.doc->>'title',''), r.name),
           case when $3 <> '' then coalesce(nullif(d.doc->>'title',''), r.name) else '' end
    from reports r
    cross join lateral (select report_dsl_for_queries(r.dsl) as doc) d
    left join lateral json_array_elements(case when $3 <> '' then d.doc->'nodes' end) n(node)
        on n.node->>'id' = $3 and n.node->>'component' = 'snk.report'
    where r.id = $2 and not r.archived
      and case when $3 = '' then
          (report_permissions(r.id,$1) & 5) = 5 or (r.active and (report_permissions(r.id,$1) & 3) <> 0)
      else report_result_visible(r.id,null,$1) and exists (
          select from json_array_elements_text(n.node->'properties'->'formats') f(format)
          where f.format = 'html'
      ) end
$$;

-- NULL в четвёртом аргументе означает визит, true/false меняет только закрепление.
create function update_home(uuid, uuid, text, boolean)
returns boolean language plpgsql as $$
begin
    -- Следующий визит увидит завершённую обрезку истории другой вкладки.
    perform from accounts where id = $1 for no key update;
    if not exists (select from home_target($1,$2,$3)) then
        return false;
    end if;

    if $4 is null then
        insert into home_items(account_id, report_id, node_id, visit)
        values ($1,$2,$3,nextval('home_visit_seq'))
        on conflict (account_id, report_id, node_id) do update set visit = excluded.visit;

        update home_items set visit = null where account_id = $1 and visit in (
            select visit from home_items where account_id = $1 and visit is not null
            order by visit desc offset 12
        );
    elsif $4 then
        insert into home_items(account_id, report_id, node_id, pinned)
        values ($1,$2,$3,true)
        on conflict (account_id, report_id, node_id) do update set pinned = true;
    else
        update home_items set pinned = false where account_id = $1 and report_id = $2 and node_id = $3;
    end if;

    delete from home_items where account_id = $1 and not pinned and visit is null;
    return true;
end
$$;

commit;
