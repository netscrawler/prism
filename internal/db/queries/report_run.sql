-- name: LastReportRunStatus :one
select prev.state
from runs prev
join runs current on current.id = sqlc.arg(current_id)
where prev.report_id = current.report_id and prev.kind in ('cron', 'manual')
  and (prev.finished_at, prev.id) < (current.finished_at, current.id)
  and prev.state <> 'cancelled'
  and (prev.state <> 'skipped' or coalesce(prev.skip_reason, '') not in ('duplicate', 'busy', 'queue_full'))
order by prev.finished_at desc, prev.id desc
limit 1;

-- name: LastReportRunSuccessHash :one
select d.hash from reports r left join dedup_state d on d.report_id = r.id
where r.name = $1 for update of r;

-- name: ListReportRuns :many
select id, report_name, kind, state, skip_reason, error_code, error_message, snapshot,
       created_at, started_at, finished_at
from runs
where report_id = (select id from reports where name = sqlc.arg(report_name))
order by created_at desc, id desc
limit sqlc.arg('limit');

-- name: DeleteReportRunsBefore :execrows
delete from runs where state not in ('queued', 'running') and finished_at < $1
  and not exists (
      select 1 from idempotency_keys
      where run_id = runs.id and created_at > statement_timestamp() - interval '24 hours'
  );

-- name: CountRunsByStateAndKind :many
select state, kind, count(*) as total from runs group by state, kind;
