begin;

alter table alert_rules
    drop constraint alert_rules_scope_kind_check,
    drop constraint alert_rules_events_check,
    add constraint alert_rules_scope_kind_check check (scope_kind in ('all','reports','groups','datasets')),
    add constraint alert_rules_events_check check (
        case when scope_kind='datasets' then cardinality(scope_ids)>0
            and events <@ array['failed','recovered','stale','timeout','quota','schema_changed']
        else events <@ array['failed','partial','interrupted','recovered'] end
    );

create table dataset_alert_state (
    rule_id uuid not null references alert_rules(id) on delete cascade,
    dataset_id uuid not null references datasets(id) on delete cascade,
    event text not null,
    last_sent_at timestamptz not null,
    primary key (rule_id,dataset_id,event)
);

create or replace function delivery_scope_visible(text,uuid[],uuid) returns boolean language sql stable as $$
    select case when $1='datasets' then not exists(
        select from unnest($2) as d(id) where coalesce(dataset_permission(d.id,$3),'use')='use')
    else exists(select from accounts where id=$3 and role='admin' and not disabled and not ad_denied)
        or case $1 when 'groups' then not exists(
            select from report_alert_groups g where g.group_id=any($2)
                and not alert_scope_visible('reports',array[g.report_id],$3))
        when 'reports' then alert_scope_visible($1,$2,$3)
        else false end
    end
$$;

commit;
