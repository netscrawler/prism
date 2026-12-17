-- name: GetDashboardClick :one
select r.dsl, (picked.click_map -> sqlc.arg(block_id)::text -> 'action')::jsonb as action,
       (picked.click_map -> sqlc.arg(block_id)::text -> 'rows' -> sqlc.arg(row_index)::int)::jsonb as row_values
from reports r
join lateral (
    select v.click_map from dashboard_versions v
    where v.report_id = r.id and v.node_id = sqlc.arg(node_id) and v.run_id = sqlc.narg(run_id)::uuid
      and v.created_at > statement_timestamp() - interval '24 hours' *
          coalesce((report_dsl_for_queries(r.dsl) #>> '{history,days}')::integer, 90)
    union all
    select l.click_map from live_results l
    join artifacts a on a.run_id = l.run_id and a.id = l.artifact_id
    where l.report_id = r.id and l.revision = r.revision and l.node_id = sqlc.arg(node_id)
      and l.id = sqlc.narg(result_id)::uuid and l.state = 'succeeded'
      and l.expires_at > statement_timestamp() and a.expires_at > statement_timestamp()
      and r.active and not r.archived
) picked on true
where r.id = sqlc.arg(report_id)::uuid
  and (sqlc.arg(privileged)::boolean
      or report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg(account_id)::uuid));
