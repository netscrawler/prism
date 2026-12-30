-- name: InsertDashboardVersion :exec
insert into dashboard_versions (
    report_id, node_id, run_id, created_at, period, params, html_path,
    size_bytes, script_hashes, click_map, defaults, report_revision
)
values ($1, $2, $3, statement_timestamp(), $4, $5, $6, $7, $8, $9, $10,
        (select r.report_revision from runs r where r.id = $3 and r.report_id = $1));

-- name: HasDashboardVersion :one
select exists (
    select 1 from dashboard_versions where report_id = $1 and node_id = $2 and run_id = $3
);

-- name: ListDashboardVersions :many
select run_id, created_at, report_revision, period, params
from dashboard_versions
where report_id = $1 and node_id = $2
  and report_result_visible(report_id, run_id, sqlc.arg(account_id)::uuid)
order by created_at desc, run_id desc;

-- name: GetDashboardVersion :one
select html_path, size_bytes, script_hashes
from dashboard_versions
where report_id = $1 and node_id = $2 and run_id = $3
  and report_result_visible(report_id, run_id, sqlc.arg(account_id)::uuid);

-- name: GetLatestDefaultDashboardVersion :one
select html_path, size_bytes, script_hashes
from dashboard_versions
where report_id = $1 and node_id = $2 and defaults
order by created_at desc, run_id desc
limit 1;

-- name: PruneDashboardVersions :many
with ranked as (
    select v.report_id, v.node_id, v.run_id, v.created_at,
           row_number() over (
               partition by v.report_id, v.node_id order by v.created_at desc, v.run_id desc
           ) as position
    from dashboard_versions v
    where (sqlc.narg(report_id)::uuid is null or v.report_id = sqlc.narg(report_id)::uuid)
      and (sqlc.narg(node_id)::text is null or v.node_id = sqlc.narg(node_id)::text)
)
delete from dashboard_versions v
using ranked n left join reports r on r.id = n.report_id
where v.report_id = n.report_id and v.node_id = n.node_id and v.run_id = n.run_id
  and (
    r.id is null
    or n.created_at < statement_timestamp() - interval '24 hours' *
         coalesce((report_dsl_for_queries(r.dsl) #>> '{history,days}')::integer, 90)
    or n.position > coalesce((report_dsl_for_queries(r.dsl) #>> '{history,max_versions}')::integer, 200)
         - sqlc.arg(reserve_count)::int
  )
returning v.html_path, v.size_bytes;

-- name: ListDashboardPaths :many
select html_path from dashboard_versions;
