-- name: ListLKReports :many
select r.id, r.name, coalesce(report_dsl_for_queries(r.dsl)->>'title', '')::text as title,
       coalesce((report_dsl_for_queries(r.dsl)->>'uses_period')::boolean, true)::boolean as uses_period,
       r.active, r.archived, r.all_access, r.updated_at,
       case when sqlc.arg('privileged')::boolean then
           array(select rg.group_id from report_access_groups rg where rg.report_id = r.id order by rg.group_id)
           else array[]::uuid[]
       end::uuid[] as groups,
       coalesce(case when sqlc.arg('privileged')::boolean then (
           select rr.status from report_runs rr
           where rr.report_name = r.name order by rr.started_at desc, rr.id desc limit 1
       ) end, '')::text as last_run_status
from reports r
where (sqlc.arg('privileged')::boolean or report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg('account_id')::uuid))
  and r.archived = sqlc.arg('archived')::boolean
  and (sqlc.narg('active')::boolean is null or r.active = sqlc.narg('active')::boolean)
  and (sqlc.narg('group_id')::uuid is null or exists (
      select 1 from report_access_groups rg where rg.report_id = r.id and rg.group_id = sqlc.narg('group_id')::uuid
        and (sqlc.arg('privileged')::boolean or exists (
            select 1 from account_groups ag where ag.account_id = sqlc.arg('account_id')::uuid and ag.group_id = rg.group_id
        ))
  ))
  and (sqlc.arg('q')::text = '' or strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
      or strpos(lower(report_dsl_for_queries(r.dsl)->>'title'), lower(sqlc.arg('q')::text)) > 0)
order by r.name
limit sqlc.arg('limit') offset sqlc.arg('offset')::bigint;

-- name: CountLKReports :one
select count(*)
from reports r
where (sqlc.arg('privileged')::boolean or report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg('account_id')::uuid))
  and r.archived = sqlc.arg('archived')::boolean
  and (sqlc.narg('active')::boolean is null or r.active = sqlc.narg('active')::boolean)
  and (sqlc.narg('group_id')::uuid is null or exists (
      select 1 from report_access_groups rg where rg.report_id = r.id and rg.group_id = sqlc.narg('group_id')::uuid
        and (sqlc.arg('privileged')::boolean or exists (
            select 1 from account_groups ag where ag.account_id = sqlc.arg('account_id')::uuid and ag.group_id = rg.group_id
        ))
  ))
  and (sqlc.arg('q')::text = '' or strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
      or strpos(lower(report_dsl_for_queries(r.dsl)->>'title'), lower(sqlc.arg('q')::text)) > 0);

-- name: GetLKReport :one
select r.id, r.name, r.dsl, r.archived, r.revision, r.updated_at, r.updated_by_id, r.updated_by_login, r.all_access,
       report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg('account_id')::uuid)::boolean as viewer_visible,
       case when sqlc.arg('privileged')::boolean then
           array(select rg.group_id from report_access_groups rg where rg.report_id = r.id order by rg.group_id)
           else array[]::uuid[]
       end::uuid[] as groups,
       s.desired_revision, s.applied_revision, s.state as scheduler_state,
       coalesce((select max(v.version) from report_versions v where v.report_id = r.id), 1)::int as version
from reports r cross join scheduler_state s
where r.id = sqlc.arg('id')::uuid;
