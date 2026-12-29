-- name: GetGroupRemovalImpact :one
-- Все назначения читаются одним снимком. ID и исходные права нужны только для ETag.
with members as (
    select a.id, a.login, a.role
    from account_groups m join accounts a on a.id=m.account_id
    where m.group_id=sqlc.arg(group_id)::uuid
), assigned as (
    select r.id,r.name,r.owner_id,r.owner_mask,r.group_mask,r.everyone_mask,r.active,r.archived
    from report_access_groups g join reports r on r.id=g.report_id
    where g.group_id=sqlc.arg(group_id)::uuid
), rights as (
    select r.id, a.login, r.active and not r.archived as published,
           report_permissions(r.id,a.id) as current_mask,
           case when a.role='admin' then 7 else
               object_permissions(r.owner_mask,r.group_mask,r.everyone_mask, r.owner_id=a.id,
                   exists (select from report_access_groups g join account_groups m using(group_id)
                           where g.report_id=r.id and m.account_id=a.id and g.group_id<>sqlc.arg(group_id)::uuid),
                   case when a.role='editor' then 7 else 3 end)
           end as remaining
    from assigned r cross join members a
), audience as (
    select id, login, (remaining & 5)=5 or (published and (remaining & 3)<>0) as retained
    from rights where (current_mask & 5)=5 or (published and (current_mask & 3)<>0)
), outcomes as (
    select id,
           array_agg(login order by login) filter (where not retained) as lost,
           array_agg(login order by login) filter (where retained) as retained
    from audience group by id
), links as (
    select 'report' as kind, r.id, r.name, to_jsonb(r) as state,
           coalesce(o.lost, '{}'::text[]) as lost, coalesce(o.retained, '{}'::text[]) as retained
    from assigned r left join outcomes o using(id)
    union all
    select 'report_alert',r.id,r.name,null,null,null
    from report_alert_groups g join reports r on r.id=g.report_id where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select 'ldap',m.id,m.ad_group_dn,to_jsonb(m.revision),null,null
    from ldap_mappings m where m.access_group_id=sqlc.arg(group_id)::uuid
    union all
    select 'alert_scope',a.id,a.name,to_jsonb(a.revision),null,null
    from alert_rules a where a.scope_kind='groups' and sqlc.arg(group_id)::uuid=any(a.scope_ids)
    union all
    select 'dataset',d.id,d.name,to_jsonb(g.level),null,null
    from dataset_grants g join datasets d on d.id=g.dataset_id
    where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select 'dashboard',d.id,d.name,to_jsonb(g.level),null,null
    from dashboard_grants g join dashboards d on d.id=g.dashboard_id
    where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select 'exploration',e.id,
           case when exploration_permission(e.id,sqlc.arg(actor)::uuid) is not null then v.name end,
           to_jsonb(g.level),null,null
    from exploration_grants g join explorations e on e.id=g.exploration_id
    join exploration_versions v on v.exploration_id=e.id and v.version=e.version
    where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select 'exploration_limits',g.id,g.name,o.limits,null,null
    from exploration_limit_overrides o join access_groups g on g.id=o.group_id
    where o.group_id=sqlc.arg(group_id)::uuid
    union all
    select 'library_panel',p.id,v.name,to_jsonb(g.level),null,null
    from library_panel_grants g join library_panels p on p.id=g.panel_id
    join library_panel_versions v on v.panel_id=p.id and v.version=p.version
    where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select 'script',s.public_id,s.name,to_jsonb(p)-'revision',null,null
    from script_access_groups g join script_access p using(script_id) join lua_scripts s on s.id=g.script_id
    where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select p.resource,p.id,case when not p.retired then p.name end,to_jsonb(p)-'revision',null,null
    from source_access_groups g join source_access p on p.id=g.source_id where g.group_id=sqlc.arg(group_id)::uuid
    union all
    select p.resource,p.id,coalesce(r.name,c.title,j.name,a.name),to_jsonb(p)-'revision',null,null
    from delivery_access_groups g join delivery_access p on p.id=g.delivery_id
    left join recipients r on p.resource='recipient' and r.public_id=p.id
    left join chats c on p.resource='chat' and c.public_id=p.id
    left join crons j on p.resource='cron' and j.public_id=p.id
    left join alert_rules a on p.resource='alert_rule' and a.id=p.id
    where g.group_id=sqlc.arg(group_id)::uuid
)
select jsonb_build_object('id',g.id,'name',g.name,'revision',g.revision,
    'members',array(select id from members order by id),
    'assignments',coalesce((select jsonb_agg(links order by kind,name,id) from links),'[]'::jsonb)
)::jsonb as snapshot
from access_groups g
join accounts actor on actor.id=sqlc.arg(actor)::uuid and actor.role='admin' and not actor.disabled and not actor.ad_denied
where g.id=sqlc.arg(group_id)::uuid;

-- name: LockDatasetsForGroup :exec
select d.id from datasets d join dataset_grants g on g.dataset_id=d.id
where g.group_id=sqlc.arg(group_id)::uuid order by d.id for update of d;

-- name: LockDashboardsForGroup :exec
select d.id from dashboards d join dashboard_grants g on g.dashboard_id=d.id
where g.group_id=sqlc.arg(group_id)::uuid order by d.id for update of d;

-- name: LockLibraryPanelsForGroup :exec
select p.id from library_panels p join library_panel_grants g on g.panel_id=p.id
where g.group_id=sqlc.arg(group_id)::uuid order by p.id for update of p;

-- name: LockExplorationsForGroup :exec
select e.id from explorations e join exploration_grants g on g.exploration_id=e.id
where g.group_id=sqlc.arg(group_id)::uuid order by e.id for update of e;
