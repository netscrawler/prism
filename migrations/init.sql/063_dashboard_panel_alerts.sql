begin;

alter table alert_rules
    add column panel jsonb,
    add column cron_id uuid references crons(public_id) on delete restrict,
    add constraint alert_rules_panel_check check (
        case when scope_kind='panel' then cardinality(scope_ids)=1 and panel is not null and cron_id is not null
        else panel is null and cron_id is null end
    ),
    drop constraint alert_rules_scope_kind_check,
    drop constraint alert_rules_events_check,
    add constraint alert_rules_scope_kind_check check (scope_kind in ('all','reports','groups','datasets','panel')),
    add constraint alert_rules_events_check check (
        case when scope_kind='panel' then events <@ array['threshold','no_data','recovered']
        when scope_kind='datasets' then cardinality(scope_ids)>0
            and events <@ array['failed','recovered','stale','timeout','quota','schema_changed']
        else events <@ array['failed','partial','interrupted','recovered'] end
    );

create or replace function delivery_scope_visible(text,uuid[],uuid) returns boolean language sql stable as $$
    select case when $1='datasets' then not exists(
        select from unnest($2) as d(id) where coalesce(dataset_permission(d.id,$3),'use')='use')
    else exists(select from accounts where id=$3 and role='admin' and not disabled and not ad_denied)
        or case $1 when 'groups' then not exists(
            select from report_alert_groups g where g.group_id=any($2)
                and not alert_scope_visible('reports',array[g.report_id],$3))
        when 'panel' then dashboard_permission($2[1],$3) is not null
        when 'reports' then alert_scope_visible($1,$2,$3)
        else false end
    end
$$;

create table panel_alert_state (
    rule_id uuid primary key references alert_rules(id) on delete cascade,
    revision bigint not null,
    tick timestamptz not null,
    state jsonb not null
);

-- Имя и получатель не меняют условие и не снимают паузу повторных уведомлений.
create function sync_panel_alert_state() returns trigger language plpgsql as $$
begin
    update panel_alert_state
    set revision=new.revision,
        state=case when new.enabled and old.enabled and old.scope_ids=new.scope_ids
                     and old.panel=new.panel then state else '{}'::jsonb end
    where rule_id=old.id and revision=old.revision;
    return new;
end
$$;

create trigger sync_panel_alert after update of revision on alert_rules
    for each row when (old.scope_kind='panel') execute procedure sync_panel_alert_state();

commit;
