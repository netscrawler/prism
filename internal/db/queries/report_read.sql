-- name: ListReports :many
select r.id, r.name, coalesce(report_dsl_for_queries(r.dsl)->>'title', '')::text as title,
       coalesce((report_dsl_for_queries(r.dsl)->>'uses_period')::boolean, true)::boolean as uses_period,
       r.active, r.archived, (r.everyone_mask & 1 <> 0)::boolean as all_access,
       report_permissions(r.id,sqlc.arg('account_id')::uuid)::int as mask,
       report_manager(r.id,sqlc.arg('account_id')::uuid)::boolean as is_manager,
       array(select g.name from report_access_groups rg join access_groups g on g.id=rg.group_id
             where rg.report_id=r.id and (sqlc.arg('privileged')::boolean or exists (
                 select 1 from account_groups ag where ag.account_id=sqlc.arg('account_id')::uuid and ag.group_id=rg.group_id
             )) order by g.name_norm)::text[] as group_names,
       (not sqlc.arg('privileged')::boolean and exists (
           select from report_access_groups rg where rg.report_id=r.id and not exists (
               select from account_groups ag where ag.account_id=sqlc.arg('account_id')::uuid and ag.group_id=rg.group_id
           )
       ))::boolean as groups_partial, r.updated_at,
       case when sqlc.arg('privileged')::boolean then
           array(select rg.group_id from report_access_groups rg where rg.report_id = r.id order by rg.group_id)
           else array[]::uuid[]
       end::uuid[] as groups,
       coalesce(case when (report_permissions(r.id,sqlc.arg('account_id')::uuid) & 5) = 5 then (
           select rr.state from runs rr
           where rr.report_id = r.id order by rr.created_at desc, rr.id desc limit 1
       ) end, '')::text as last_run_status
from reports r
where ((report_permissions(r.id,sqlc.arg('account_id')::uuid) & 5) = 5 or (r.active and not r.archived and (report_permissions(r.id,sqlc.arg('account_id')::uuid) & 3) <> 0))
  and r.archived = sqlc.arg('archived')::boolean
  and (sqlc.narg('active')::boolean is null or r.active = sqlc.narg('active')::boolean)
  and (coalesce(cardinality(sqlc.arg('group_ids')::uuid[]), 0) = 0 or exists (
      select 1 from report_access_groups rg where rg.report_id = r.id and rg.group_id = any(sqlc.arg('group_ids')::uuid[])
        and (sqlc.arg('privileged')::boolean or exists (
            select 1 from account_groups ag where ag.account_id = sqlc.arg('account_id')::uuid and ag.group_id = rg.group_id
        ))
  ))
  and (sqlc.arg('q')::text = '' or strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
      or strpos(lower(report_dsl_for_queries(r.dsl)->>'title'), lower(sqlc.arg('q')::text)) > 0)
order by r.name
limit sqlc.arg('limit') offset sqlc.arg('offset')::bigint;

-- name: CountReports :one
select count(*)
from reports r
where ((report_permissions(r.id,sqlc.arg('account_id')::uuid) & 5) = 5 or (r.active and not r.archived and (report_permissions(r.id,sqlc.arg('account_id')::uuid) & 3) <> 0))
  and r.archived = sqlc.arg('archived')::boolean
  and (sqlc.narg('active')::boolean is null or r.active = sqlc.narg('active')::boolean)
  and (coalesce(cardinality(sqlc.arg('group_ids')::uuid[]), 0) = 0 or exists (
      select 1 from report_access_groups rg where rg.report_id = r.id and rg.group_id = any(sqlc.arg('group_ids')::uuid[])
        and (sqlc.arg('privileged')::boolean or exists (
            select 1 from account_groups ag where ag.account_id = sqlc.arg('account_id')::uuid and ag.group_id = rg.group_id
        ))
  ))
  and (sqlc.arg('q')::text = '' or strpos(lower(r.name), lower(sqlc.arg('q')::text)) > 0
      or strpos(lower(report_dsl_for_queries(r.dsl)->>'title'), lower(sqlc.arg('q')::text)) > 0);

-- name: GetReport :one
select r.id, r.name, r.dsl, r.active, r.archived, r.revision, r.updated_at, r.updated_by_id, r.updated_by_login, (r.everyone_mask & 1 <> 0)::boolean as all_access,
       report_permissions(r.id,sqlc.arg('account_id')::uuid)::int as mask,
       report_manager(r.id,sqlc.arg('account_id')::uuid)::boolean as is_manager,
       array(select g.name from report_access_groups rg join access_groups g on g.id=rg.group_id
             where rg.report_id=r.id and (sqlc.arg('privileged')::boolean or exists (
                 select 1 from account_groups ag where ag.account_id=sqlc.arg('account_id')::uuid and ag.group_id=rg.group_id
             )) order by g.name_norm)::text[] as group_names,
       (not sqlc.arg('privileged')::boolean and exists (
           select from report_access_groups rg where rg.report_id=r.id and not exists (
               select from account_groups ag where ag.account_id=sqlc.arg('account_id')::uuid and ag.group_id=rg.group_id
           )
       ))::boolean as groups_partial,
       (r.active and not r.archived and (report_permissions(r.id,sqlc.arg('account_id')::uuid) & 3) <> 0)::boolean as viewer_visible,
       case when sqlc.arg('privileged')::boolean then
           array(select rg.group_id from report_access_groups rg where rg.report_id = r.id order by rg.group_id)
           else array[]::uuid[]
       end::uuid[] as groups,
       s.desired_revision, s.applied_revision, s.state as scheduler_state,
       coalesce((select max(v.version) from report_versions v where v.report_id = r.id), 1)::int as version
from reports r cross join scheduler_state s
where r.id = sqlc.arg('id')::uuid;
