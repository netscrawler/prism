-- name: LatestDashboardRun :one
select run_id
from dashboard_versions
where report_id = $1 and node_id = $2
  and report_result_visible(report_id, run_id, sqlc.arg(account_id)::uuid)
order by created_at desc, run_id desc
limit 1;

-- name: GetLiveDashboard :one
select sqlc.embed(a), l.script_hashes
from live_results l
join artifacts a on a.run_id = l.run_id and a.id = l.artifact_id
join reports r on r.id = l.report_id and r.revision = l.revision
where l.id = sqlc.arg(result_id) and l.report_id = sqlc.arg(report_id)
  and l.node_id = sqlc.arg(node_id) and l.state = 'succeeded'
  and l.expires_at > statement_timestamp() and a.expires_at > statement_timestamp()
  and r.active and not r.archived
  and report_result_visible(r.id, l.run_id, sqlc.arg(account_id)::uuid);
