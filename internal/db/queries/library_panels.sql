-- name: ListLibraryPanels :one
with catalog as (
    select p.id, v.name, p.version, p.revision, library_panel_permission(p.id,sqlc.arg(actor)::uuid)::text as level
    from library_panels p join library_panel_versions v on v.panel_id=p.id and v.version=p.version
), visible as (
    select * from catalog where level is not null
), page as (
    select * from visible order by name, id
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select (select count(*) from visible)::bigint as total,
       coalesce(json_agg(page order by page.name, page.id), '[]'::json)::json as items
from page;

-- name: GetLibraryPanel :one
with item as (
    select p.id, p.revision, p.version, library_panel_permission(p.id,sqlc.arg(actor)::uuid)::text as level
    from library_panels p where p.id=sqlc.arg(id)
)
select i.id, v.name, i.version, i.revision, i.level, v.panel
from item i join library_panel_versions v on v.panel_id=i.id and v.version=i.version
where i.level is not null;

-- name: ListLibraryVersions :one
with access as (
    select library_panel_permission(sqlc.arg(id)::uuid,sqlc.arg(actor)::uuid)::text as level
), page as (
    select version, name, created_at, created_by, panel from library_panel_versions
    where panel_id=sqlc.arg(id) order by version desc
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select level, (select count(*) from library_panel_versions v where v.panel_id=sqlc.arg(id))::bigint as total,
       (select coalesce(json_agg(page order by page.version desc), '[]'::json) from page)::json as items
from access where level is not null;

-- name: ShareLibraryPanel :one
select p.id from library_panels p
where p.id=sqlc.arg(id) and library_panel_permission(p.id,sqlc.arg(actor)::uuid) is not null
for share nowait;

-- name: LockLibraryPanel :one
select id from library_panels where id=$1 for update;

-- name: CreateLibraryPanel :exec
insert into library_panels(id, owner_id) values ($1,$2);

-- name: AdvanceLibraryPanel :exec
update library_panels set version=version+1, revision=revision+1 where id=$1;

-- name: InsertLibraryVersion :exec
insert into library_panel_versions(panel_id,version,name,panel,created_by) values ($1,$2,$3,$4,$5);

-- name: GetLibraryAccess :one
with item as (
    select id, owner_id, revision, library_panel_permission(id, sqlc.arg(actor)::uuid)::text as level
    from library_panels ds where ds.id=sqlc.arg(id)
)
select i.revision, i.level,
       (case when i.level='manage' then jsonb_build_object(
           'owner_id', i.owner_id,
           'everyone', (select level from library_panel_grants where panel_id=i.id and account_id is null and group_id is null),
           'users', coalesce((select jsonb_agg(jsonb_build_object('id', account_id, 'level', level) order by account_id)
                              from library_panel_grants where panel_id=i.id and account_id is not null), '[]'),
           'groups', coalesce((select jsonb_agg(jsonb_build_object('id', group_id, 'level', level) order by group_id)
                               from library_panel_grants where panel_id=i.id and group_id is not null), '[]')
       ) end)::jsonb as assignments
from item i where i.level is not null;

-- name: UpdateLibraryOwner :exec
update library_panels set owner_id=$1, revision=revision+1 where id=$2;

-- name: ClearLibraryGrants :exec
delete from library_panel_grants where panel_id=$1;

-- name: InsertLibraryGrants :exec
insert into library_panel_grants(panel_id, account_id, group_id, level)
select sqlc.arg(panel_id)::uuid, id, null, level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'users') as u(id uuid,level dashboard_level)
union all
select sqlc.arg(panel_id)::uuid, null, id, level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'groups') as g(id uuid,level dashboard_level)
union all
select sqlc.arg(panel_id)::uuid, null, null, (sqlc.arg(input)::jsonb->>'everyone')::dashboard_level
where sqlc.arg(input)::jsonb->>'everyone' is not null;
