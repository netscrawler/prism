begin;

drop function report_visible_to(uuid, boolean, boolean, boolean, uuid);

alter table reports
    drop column all_access,
    add column creator_id uuid,
    add column owner_id uuid references accounts(id) on delete set null,
    add column owner_mask int not null default 7 check (owner_mask in (5,7)),
    add column group_mask int not null default 0 check (group_mask between 0 and 7),
    add column everyone_mask int not null default 0 check (everyone_mask between 0 and 7);

-- Старые группы задают охват тревог. Новые назначения больше его не меняют.
create table report_alert_groups (
    report_id uuid not null references reports(id) on delete cascade,
    group_id uuid not null references access_groups(id) on delete cascade,
    primary key (report_id,group_id)
);
insert into report_alert_groups select report_id, group_id from report_access_groups;

create function report_manager(uuid, uuid)
returns boolean language sql stable as $$
    select exists (
        select from reports r join accounts a on a.id=$2
        where r.id=$1 and not a.disabled and not a.ad_denied
          and (a.role='admin' or (a.role='editor' and r.owner_id=a.id))
    )
$$;

create function report_permissions(uuid, uuid)
returns int language sql stable as $$
    select coalesce((
        select case when a.role='admin' then 7
                    else object_permissions(r.owner_mask, r.group_mask, r.everyone_mask,
                        r.owner_id=a.id, exists (
                            select from report_access_groups g join account_groups m using(group_id)
                            where g.report_id=r.id and m.account_id=a.id
                        ), case when a.role='editor' then 7 else 3 end)
               end
        from reports r join accounts a on a.id=$2
        where r.id=$1 and not a.disabled and not a.ad_denied
    ),0)
$$;

-- Готовый дашборд виден с просмотром. Одного запуска хватает только для своего результата.
create function report_result_visible(uuid, uuid, uuid)
returns boolean language sql stable as $$
    select exists (
        select from reports r
        where r.id=$1 and (
            (report_permissions(r.id,$3) & 5)=5 or
            (r.active and not r.archived and (
                (report_permissions(r.id,$3) & 1)<>0 or
                ((report_permissions(r.id,$3) & 2)<>0 and exists (
                    select from runs j where j.id=$2 and j.report_id=r.id and j.author_id=$3
                ))
            ))
        )
    )
$$;

-- Один предикат для журнала, счётчика, вариантов фильтра и скачивания.
create function journal_run_visible(uuid, uuid, text, uuid, boolean)
returns boolean language sql stable as $$
    select case
        when $3='preview' then $5 and $2=$4
        when $1 is null then $5
        when $5 and (report_permissions($1,$4) & 5)=5 then true
        when $5 and not exists (select from reports where id=$1) then
            $2=$4 or exists (select from accounts where id=$4 and role='admin' and not disabled and not ad_denied)
        else $2=$4 and ($5 or $3 in ('web','telegram','view'))
             and (report_permissions($1,$4) & 3)<>0
             and exists (select from reports where id=$1 and active and not archived)
    end
$$;

-- Скрытое назначение нельзя потерять при замене всего охвата.
create function alert_scope_visible(text, uuid[], uuid)
returns boolean language sql stable as $$
    select $1 <> 'reports'
        or exists (select from accounts where id=$3 and role='admin' and not disabled and not ad_denied)
        or not exists (
            select from unnest($2) as scope(id)
            where not exists (
                select from reports r where r.id=scope.id and (
                    (report_permissions(r.id,$3) & 5)=5 or
                    (r.active and not r.archived and (report_permissions(r.id,$3) & 3)<>0)
                )
            )
        )
$$;

commit;
