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
join reports r on r.id = l.report_id
where l.id = sqlc.arg(result_id) and l.report_id = sqlc.arg(report_id)
  and l.node_id = sqlc.arg(node_id) and l.state = 'succeeded'
  and l.expires_at > statement_timestamp() and a.expires_at > statement_timestamp()
  and ((r.active and not r.archived and r.revision = l.revision)
       or ((not r.active or r.archived) and l.node_id like 'view:%' and l.revision <= r.revision))
  and report_result_visible(r.id, l.run_id, sqlc.arg(account_id)::uuid);

-- name: FindOutputResults :many
-- Выключение меняет ревизию. Для чтения допускаем прошлое представление с теми же фильтрами.
select picked.id, picked.created_at, picked.revision::bigint as revision,
       picked.history::boolean as history, picked.no_data::boolean as no_data,
       picked.html_path, picked.size_bytes, picked.run_id, picked.artifact_id, picked.expires_at
from (
    select v.run_id as id, v.run_id, v.created_at, v.report_revision as revision,
           true as history, false as no_data, v.period, v.params, v.html_path, v.size_bytes, null::uuid as artifact_id, null::timestamptz as expires_at
    from dashboard_versions v
    where v.report_id = sqlc.arg(report_id) and v.node_id = sqlc.arg(node_id)
    union all
    select l.id, l.run_id, l.created_at, l.revision,
           false, l.artifact_id is null, j.snapshot->'period', j.snapshot#>'{params,values}', '', coalesce(a.size_bytes, 0), l.artifact_id, a.expires_at
    from live_results l join runs j on j.id = l.run_id
    left join artifacts a on a.run_id = l.run_id and a.id = l.artifact_id
    where sqlc.arg(read_only)::boolean and l.report_id = sqlc.arg(report_id)
      and l.node_id = sqlc.arg(view_target) and l.state = 'succeeded'
      and l.expires_at > statement_timestamp()
      and (l.artifact_id is null or a.expires_at > statement_timestamp())
) picked
where (picked.revision = sqlc.arg(revision)::bigint
       or (sqlc.arg(inactive)::boolean and picked.revision < sqlc.arg(revision)))
  and (picked.period - 'preset') is not distinct from (sqlc.narg(period)::jsonb - 'preset')
  and picked.params = sqlc.arg(params)::jsonb
  and report_result_visible(sqlc.arg(report_id)::uuid, picked.run_id, sqlc.arg(account_id)::uuid)
order by picked.created_at desc, picked.id desc;
