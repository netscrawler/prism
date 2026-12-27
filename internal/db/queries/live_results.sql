-- name: LookupLiveResult :one
select pending.run_id as pending_run_id, pending.author_id as pending_author_id,
       coalesce(pending.active, false)::boolean as pending_active,
       prior.id as result_id, prior.created_at as generated_at,
       prior.run_id as result_run_id, prior.artifact_id, prior.expires_at,
       coalesce(prior.size_bytes, 0)::bigint as size_bytes,
       coalesce(prior.created_at > statement_timestamp() - sqlc.arg(ttl)::interval, false)::boolean as fresh,
       coalesce(prior.id is not null and prior.artifact_id is null, false)::boolean as no_data
from (values (sqlc.arg(live_key)::bytea)) as k(live_key)
left join lateral (
    select l.run_id, r.author_id,
           r.state in ('queued', 'running') and r.view_cancel_requested_at is null as active
    from live_results l left join runs r on r.id = l.run_id
    where l.live_key = k.live_key and l.state = 'running'
) pending on true
left join lateral (
    select l.id, l.created_at, l.run_id, l.artifact_id, a.expires_at, a.size_bytes
    from live_results l
    left join artifacts a on a.run_id=l.run_id and a.id=l.artifact_id
    where l.live_key = k.live_key and l.state = 'succeeded' and l.expires_at > statement_timestamp()
      and (l.artifact_id is null or a.expires_at > statement_timestamp())
    order by l.created_at desc, l.id desc
    limit 1
) prior on true;

-- name: CountQueuedRunsExceptAuthorView :one
select count(*) from runs
where state = 'queued' and (kind <> 'view' or author_id is distinct from sqlc.arg(author_id)::uuid);

-- name: SupersedeAuthorViews :exec
update runs
set state = case when state = 'queued' then 'cancelled' else state end,
    finished_at = case when state = 'queued' then clock_timestamp() else finished_at end,
    error_code = case when state = 'queued' then sqlc.arg(error_code)::text else error_code end,
    error_message = case when state = 'queued' then sqlc.arg(error_message)::text else error_message end,
    view_cancel_requested_at = case when state = 'running' then clock_timestamp() else null end
where author_id = sqlc.arg(author_id)::uuid and kind = 'view'
  and state in ('queued', 'running') and view_cancel_requested_at is null;

-- name: ViewCancelRequested :one
select (view_cancel_requested_at is not null)::boolean as requested
from runs where id = $1;

-- name: GetOptionsRun :one
select l.id, l.state as cache_state, r.state as run_state, r.error_code
from live_results l join runs r on r.id = l.run_id
where l.run_id = $1 and r.kind = 'view';

-- name: LockViewRunCancellation :one
select (view_cancel_requested_at is not null)::boolean as requested
from runs where id = $1 and kind = 'view' and state = 'running'
for update;

-- name: RetirePendingLiveResult :exec
update live_results set state = 'failed'
where run_id = $1 and state = 'running';

-- name: ReserveLiveResult :exec
insert into live_results (id, live_key, run_id, report_id, revision, node_id, state, created_at, expires_at)
values (
    sqlc.arg(id), sqlc.arg(live_key), sqlc.arg(run_id), sqlc.arg(report_id),
    sqlc.arg(revision), sqlc.arg(node_id), 'running', statement_timestamp(),
    statement_timestamp() + sqlc.arg(retention)::interval
);

-- name: PublishLiveResult :one
with published as (
    update live_results l
    set state = 'succeeded', artifact_id = sqlc.narg(artifact_id), script_hashes = sqlc.narg(script_hashes),
        click_map = sqlc.narg(click_map), expires_at = sqlc.arg(finished)::timestamptz + (l.expires_at - l.created_at),
        created_at = sqlc.arg(finished)::timestamptz
    where l.run_id = sqlc.arg(run_id) and l.state = 'running'
      and (sqlc.narg(artifact_id)::uuid is null or exists (
          select 1 from artifacts a where a.run_id = l.run_id and a.id = sqlc.narg(artifact_id)::uuid
      ))
    returning l.run_id, l.artifact_id, l.expires_at
), renewed as (
    update artifacts a set expires_at = p.expires_at
    from published p where a.run_id = p.run_id and a.id = p.artifact_id
)
select count(*) from published;

-- name: DeleteExpiredLiveResults :exec
delete from live_results l
where l.expires_at <= statement_timestamp()
  and not exists (select 1 from runs r where r.id = l.run_id and r.state in ('queued', 'running'))
  and not exists (select 1 from artifacts a where a.run_id = l.run_id);

-- name: GetViewStatus :one
select l.id, l.revision, l.created_at as generated_at, l.node_id, l.artifact_id, l.state as cache_state,
       (l.state = 'running' and r.state in ('queued', 'running'))::boolean as pending,
       (r.view_cancel_requested_at is not null or coalesce(r.error_code = 'view_superseded', false))::boolean as superseded,
       (l.expires_at <= statement_timestamp() or
        (l.artifact_id is not null and (a.id is null or a.expires_at <= statement_timestamp())))::boolean as expired,
       a.expires_at, coalesce(a.size_bytes, 0)::bigint as size_bytes, coalesce(a.format, '')::text as format
from live_results l
join runs r on r.id = l.run_id and r.kind = 'view'
left join artifacts a on a.run_id = l.run_id and a.id = l.artifact_id
where l.run_id = sqlc.arg(run_id) and l.report_id = sqlc.arg(report_id)
  and report_result_visible(l.report_id, l.run_id, sqlc.arg(account_id)::uuid);
