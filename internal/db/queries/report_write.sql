-- name: ReserveReportName :execrows
insert into report_names (name_norm) values ($1) on conflict (name_norm) do nothing;

-- name: LockReportForWrite :one
select name, revision, archived, active, dsl, owner_id, everyone_mask from reports where id = $1 for update;

-- name: UpdateReportAccess :exec
update reports
set owner_id = sqlc.arg(owner_id), owner_mask = sqlc.arg(owner_mask), group_mask = sqlc.arg(group_mask),
    everyone_mask = sqlc.arg(everyone_mask), revision = revision + 1,
    updated_at = now(), updated_by_id = sqlc.arg(updated_by_id), updated_by_login = sqlc.arg(updated_by_login)
where id = sqlc.arg(id);

-- name: ReplaceReportAccessGroups :exec
with removed as (
    delete from report_access_groups
    where report_id = sqlc.arg(report_id)::uuid and not (group_id = any(sqlc.arg(ids)::uuid[]))
)
insert into report_access_groups (report_id, group_id)
select sqlc.arg(report_id)::uuid, unnest(sqlc.arg(ids)::uuid[])
on conflict (report_id, group_id) do nothing;

-- name: SetReportArchived :exec
update reports
set archived = sqlc.arg(archived), dsl = sqlc.arg(dsl), active = false,
    revision = revision + 1, updated_at = now(),
    updated_by_id = sqlc.arg(updated_by_id), updated_by_login = sqlc.arg(updated_by_login)
where id = sqlc.arg(id);

-- name: DeleteArchivedReport :exec
delete from reports where id = $1 and archived;

-- name: ReportAccessPolicy :one
select name, active, archived, report_permissions(id,sqlc.arg(actor)::uuid)::int as mask,
       report_manager(id,sqlc.arg(actor)::uuid)::boolean as is_manager
from reports where id=sqlc.arg(id);

-- name: GetReportAccess :one
select r.owner_id, r.creator_id, r.owner_mask, r.group_mask, r.everyone_mask, r.revision, r.archived,
       report_manager(r.id,sqlc.arg(actor)::uuid)::boolean as is_manager,
       report_permissions(r.id,sqlc.arg(actor)::uuid)::int as mask, r.active,
       array(select group_id from report_access_groups where report_id=r.id order by group_id)::uuid[] as group_ids
from reports r where r.id=sqlc.arg(id);

-- name: UpdateReportDSL :exec
update reports
set dsl = sqlc.arg(dsl), active = sqlc.arg(active), revision = revision + 1,
    updated_at = now(), updated_by_id = sqlc.arg(updated_by_id), updated_by_login = sqlc.arg(updated_by_login)
where id = sqlc.arg(id);

-- name: AppendReportVersion :exec
insert into report_versions (report_id, version, dsl, author_id, author_login, created_at, comment)
select r.id, coalesce((select max(v.version) from report_versions v where v.report_id = r.id), 0) + 1,
       r.dsl, r.updated_by_id, r.updated_by_login, r.updated_at, sqlc.narg(comment)::text
from reports r
where r.id = sqlc.arg(report_id)::uuid;

-- name: ReplaceReportRecipients :exec
with removed as (
    delete from report_recipients
    where report_id = sqlc.arg(report_id)::uuid and not (recipient_id = any(sqlc.arg(ids)::int[]))
)
insert into report_recipients (report_id, recipient_id)
select sqlc.arg(report_id)::uuid, unnest(sqlc.arg(ids)::int[])
on conflict (report_id, recipient_id) do nothing;

-- name: ReplaceReportCrons :exec
with removed as (
    delete from report_crons
    where report_id = sqlc.arg(report_id)::uuid and not (cron_id = any(sqlc.arg(ids)::int[]))
)
insert into report_crons (report_id, cron_id)
select sqlc.arg(report_id)::uuid, unnest(sqlc.arg(ids)::int[])
on conflict (report_id, cron_id) do nothing;
