-- name: CountReportVersions :one
select count(v.version)
from reports r
left join report_versions v on v.report_id = r.id
where r.id = sqlc.arg(report_id)::uuid and (report_permissions(r.id,sqlc.arg(actor)::uuid) & 5)=5
group by r.id;

-- name: ListReportVersions :many
select version, author_id, author_login, created_at, comment
from report_versions
where report_id = sqlc.arg(report_id)::uuid
  and (report_permissions(report_id,sqlc.arg(actor)::uuid) & 5)=5
order by created_at desc, version desc
limit sqlc.arg('limit') offset sqlc.arg('offset')::bigint;

-- name: GetReportVersion :one
select version, author_id, author_login, created_at, comment, dsl
from report_versions
where report_id = sqlc.arg(report_id)::uuid
  and (report_permissions(report_id,sqlc.arg(actor)::uuid) & 5)=5 and version = sqlc.arg(version)::int;

-- name: CurrentRunReportVersion :one
select version, author_id from report_versions where report_id = $1 order by version desc limit 1;
