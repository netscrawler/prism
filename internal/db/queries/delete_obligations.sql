-- name: ClaimDeleteObligation :one
with candidate as (
    select waiting.id from delete_obligations waiting
    where waiting.state = 'pending' and waiting.due_at <= sqlc.arg(attempted_at)
      and (waiting.last_attempt_at is null or waiting.last_attempt_at <= sqlc.arg(retry_before))
    order by waiting.due_at, waiting.id
    limit 1
    for update skip locked
)
update delete_obligations o
set attempts = o.attempts + 1, last_attempt_at = sqlc.arg(attempted_at)
from candidate
where o.id = candidate.id
returning o.*;

-- name: StartCleanupRun :exec
insert into runs (id, kind, state, report_id, report_name, snapshot, started_at, deadline_at)
select sqlc.arg(run_id), 'cleanup', 'running', source.report_id, source.report_name,
       jsonb_build_object('cleanup_obligation_id', o.id), sqlc.arg(started_at), sqlc.arg(deadline_at)
from delete_obligations o left join runs source on source.id = o.source_run_id
where o.id = sqlc.arg(obligation_id);

-- name: FinishDeleteObligation :exec
update delete_obligations
set state = sqlc.arg(state), first_failed_at = coalesce(first_failed_at, sqlc.narg(first_failure))
where id = sqlc.arg(id) and state = 'pending';
