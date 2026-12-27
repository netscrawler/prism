-- name: ListManagedConnections :many
select sqlc.embed(c), source_permissions(c.id,sqlc.arg(actor)::uuid)::int as mask,
       script_manager(a.owner_id,sqlc.arg(actor)::uuid)::boolean as can_manage,
       ((c.kind <> 'prometheus' or coalesce(c.properties->>'grafana','') = ''
           or (source_permissions(g.id,sqlc.arg(actor)::uuid) & 2) <> 0)
           and (c.http_secret_name is null or (source_permissions(s.id,sqlc.arg(actor)::uuid) & 2) <> 0))::boolean as link_allowed,
       case when (source_permissions(s.id,sqlc.arg(actor)::uuid) & 3) <> 0 then s.id end::uuid as credential_id
from connections c join source_access a on a.id=c.id
left join secrets s on s.name=c.http_secret_name
left join connections g on g.kind='grafana' and g.name=c.properties->>'grafana'
where (sqlc.narg(id)::uuid is null or c.id=sqlc.narg(id))
    and (sqlc.narg(id)::uuid is not null or c.name not like '@report:%')
    and (sqlc.arg(kind)::text='' or c.kind=sqlc.arg(kind))
    and (not sqlc.arg(mine)::boolean or a.owner_id=sqlc.arg(actor))
    and (source_permissions(c.id,sqlc.arg(actor)::uuid) & 1) <> 0
order by c.name;

-- name: LockConnectionEditor :one
select id from accounts where id=$1 and role in ('editor','admin')
    and not disabled and not ad_denied and not must_change_password for share;

-- name: CanUseGrafana :one
select ((source_permissions(id,sqlc.arg(actor)::uuid) & 2) <> 0)::boolean as allowed
from connections where kind='grafana' and name not like '@report:%' and name=sqlc.arg(name);

-- name: ListConnectionUsageReportsWithAccess :many
select id, name, dsl, archived, ((report_permissions(id,sqlc.arg(actor)::uuid) & 5)=5)::boolean as visible
from reports order by name;

-- name: ListPrometheusDependencies :many
select id, (name not like '@report:%' and (source_permissions(id,sqlc.arg(actor)::uuid) & 1) <> 0)::boolean as visible
from connections
where kind = 'prometheus' and properties->>'grafana' = sqlc.arg(grafana_name)::text
order by id;
