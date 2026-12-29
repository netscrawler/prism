-- name: GetExplorationLimits :one
select jsonb_build_object(
    'global', e.limits, 'revision', e.revision,
    'groups', array(select jsonb_build_object('id',group_id,'limits',limits)
                    from exploration_limit_overrides where group_id is not null order by group_id),
    'users', array(select jsonb_build_object('id',account_id,'limits',limits)
                   from exploration_limit_overrides where account_id is not null order by account_id)
)::jsonb as snapshot
from exploration_limits e
join accounts actor on actor.id=sqlc.arg(actor)::uuid and actor.role='admin'
    and not actor.disabled and not actor.ad_denied;

-- name: LockExplorationLimits :exec
select singleton from exploration_limits for update;

-- name: LockExplorationLimitAccounts :exec
-- Блокируем также снимаемые назначения до сравнения версии документа.
select id from accounts where id=any(sqlc.arg(ids)::uuid[])
    or id in (select account_id from exploration_limit_overrides)
order by id for share;

-- name: LockExplorationLimitGroups :exec
select id from access_groups where id=any(sqlc.arg(ids)::uuid[])
    or id in (select group_id from exploration_limit_overrides)
order by id for key share;

-- name: ResetExplorationLimits :exec
with cleared as (delete from exploration_limit_overrides)
update exploration_limits set limits=sqlc.arg(settings)::jsonb->'global', revision=revision+1;

-- name: SetExplorationOverrides :exec
insert into exploration_limit_overrides (group_id, account_id, limits)
select (g->>'id')::uuid, null::uuid, g->'limits'
from jsonb_array_elements(sqlc.arg(settings)::jsonb->'groups') g
union all
select null::uuid, (u->>'id')::uuid, u->'limits'
from jsonb_array_elements(sqlc.arg(settings)::jsonb->'users') u;

-- name: EffectiveExplorationLimits :one
with group_min as (
    select field.key as name, min(field.value::bigint) as value
    from account_groups m join exploration_limit_overrides o using (group_id)
    cross join lateral jsonb_each_text(o.limits) as field(key,value)
    where m.account_id=sqlc.arg(account_id)::uuid
    group by field.key
)
select (e.limits || coalesce((select jsonb_object_agg(group_min.name,group_min.value) from group_min),'{}'::jsonb)
                 || coalesce(u.limits,'{}'::jsonb))::jsonb as limits
from exploration_limits e
join accounts a on a.id=sqlc.arg(account_id)::uuid
left join exploration_limit_overrides u on u.account_id=a.id;
