-- name: LockRunEnqueue :exec
select pg_advisory_xact_lock(1381322323, 1);

-- name: CountQueuedRuns :one
select count(*) from runs where state = 'queued';

-- name: EnqueueRun :execrows
insert into runs (
    id, kind, state, report_id, report_name, report_revision, author_id,
    author_login, cron_id, event_type, scheduled_at, created_at, snapshot
)
values (
    sqlc.arg(id), sqlc.arg(kind), 'queued', sqlc.narg(report_id), sqlc.narg(report_name),
    sqlc.narg(report_revision), sqlc.narg(author_id), sqlc.narg(author_login),
    sqlc.narg(cron_id), sqlc.narg(event_type), sqlc.narg(scheduled_at),
    clock_timestamp(), sqlc.narg(snapshot)
)
on conflict (report_id)
    where state in ('queued', 'running') and kind in ('cron', 'manual')
    do nothing;

-- name: NotifyRunQueued :exec
select pg_notify('runs', '');

-- name: LockRunClaim :exec
select pg_advisory_xact_lock(1381322323, 2);

-- name: ClaimRun :one
with active as (
    select count(*) as total, count(*) filter (where kind = 'view') as views
        from runs where state = 'running' and kind <> 'cleanup'
), candidate as (
    select queued.id from runs queued cross join active
    where queued.state = 'queued'
      and queued.created_at > sqlc.arg(queued_after)::timestamptz
      and active.total < sqlc.arg(concurrency)::bigint
      and (queued.kind <> 'view' or (
          active.views < sqlc.arg(view_slots)::bigint
          and not exists (
              select 1 from runs r
              where r.kind = 'view' and r.state = 'running' and r.author_id = queued.author_id
          )
      ))
    order by queued.created_at, queued.id
    limit 1
    for update of queued skip locked
)
update runs r set state = 'running',
                  started_at = sqlc.arg(running_since)::timestamptz,
                  deadline_at = sqlc.arg(deadline)::timestamptz
from candidate where r.id = candidate.id
returning r.*;

-- name: ListExpiredQueuedRuns :many
select id, report_id, kind from runs
where state = 'queued' and created_at <= sqlc.arg(queued_before)::timestamptz
order by created_at, id;

-- name: ExpireQueuedRun :one
update runs set state = 'failed',
                finished_at = sqlc.arg(finished_at)::timestamptz,
                error_code = 'queue_timeout',
                error_message = 'Превышено время ожидания в очереди.'
where id = sqlc.arg(id) and state = 'queued'
returning *;

-- name: FinishRunningRun :execrows
update runs set state = sqlc.arg(state)::text,
                finished_at = sqlc.arg(finished_at)::timestamptz,
                error_code = nullif(sqlc.arg(error_code)::text, ''),
                error_message = nullif(sqlc.arg(error_message)::text, ''),
                skip_reason = nullif(sqlc.arg(skip_reason)::text, ''),
                data_hash = nullif(sqlc.arg(data_hash)::text, '')
where id = sqlc.arg(id) and runs.state = 'running';

-- name: LockRunDedupReport :one
select r.id from reports r join runs j on j.report_id = r.id
where j.id = $1 and j.state = 'running' and j.kind in ('cron', 'manual')
for update of r;

-- name: SaveRunDedupHash :exec
insert into dedup_state (report_id, hash, updated_at) values ($1, $2, $3)
on conflict (report_id) do update set hash = excluded.hash, updated_at = excluded.updated_at;

-- name: InsertSkippedCronRun :exec
insert into runs (id, kind, state, report_id, report_name, report_revision, cron_id, event_type, scheduled_at, finished_at, skip_reason)
values (sqlc.arg(id), 'cron', 'skipped', sqlc.arg(report_id), sqlc.arg(report_name),
        sqlc.arg(report_revision), sqlc.arg(cron_id), sqlc.arg(event_type), sqlc.arg(scheduled_at),
        clock_timestamp(), sqlc.arg(skip_reason));

-- name: CancelQueuedReportRuns :exec
update runs set state = 'cancelled', finished_at = clock_timestamp(),
                error_code = 'report_archived', error_message = 'Отчёт архивирован.'
where state = 'queued' and report_id = sqlc.arg(report_id);

-- name: ReportHasUnfinishedRuns :one
-- До первой записи отчёта только ID подключения связывает пробу с отчётом.
select exists (
    select from runs
    where state in ('queued', 'running') and kind <> 'cleanup'
      and (report_id = sqlc.arg(report_id)::uuid or (
          kind in ('preview', 'test') and report_id is null
          and exists (
              select from report_connections c
              where c.report_id = sqlc.arg(report_id)::uuid
                and snapshot->'connections' @> jsonb_build_array(jsonb_build_object('id', c.connection_id))
          )
      ))
);

-- name: CancelQueuedAuthorRuns :exec
update runs set state = 'cancelled', finished_at = clock_timestamp(),
                error_code = 'account_disabled', error_message = 'Учётная запись отключена или удалена.'
where state = 'queued' and author_id = sqlc.arg(author_id);

-- name: CancelQueuedTelegramDeliveries :execrows
update runs set state = 'cancelled', finished_at = clock_timestamp(),
                error_code = 'telegram_unlinked', error_message = 'Привязка Telegram удалена.'
where state = 'queued' and author_id = sqlc.arg(author_id)
  and kind in ('telegram', 'test', 'web') and snapshot->>'telegram_chat_id' is not null;

-- name: CheckCronRunTarget :one
select exists(select 1 from reports r
    join report_crons rc on rc.report_id = r.id
    join crons c on c.id = rc.cron_id
    where r.id = sqlc.arg(report_id) and r.active and not r.archived
      and c.id = sqlc.arg(cron_id) and c.is_active and c.event_type = sqlc.arg(event_type));

-- name: LockReportForRun :one
select * from reports where id=$1 for share;

-- name: GetRunTelegramID :one
select telegram_id from accounts where id = $1;

-- name: GetRunAuthor :one
select source, role, permissions, disabled, must_change_password, ad_denied, ad_checked_at, telegram_id, email
from accounts where id = $1;

-- name: GetVisibleRunReport :one
select r.active, r.archived
from reports r
where r.id = sqlc.arg(report_id)::uuid and
    (sqlc.arg(system_run)::boolean or (
        (report_permissions(r.id, sqlc.arg(account_id)::uuid) & 2)<>0
        and (not sqlc.arg(draft)::boolean or (report_permissions(r.id,sqlc.arg(account_id)::uuid) & 5)=5)
    ));

-- name: HasUnfinishedAuthorRun :one
select exists (
    select 1 from runs where author_id = sqlc.arg(author_id)::uuid
      and state in ('queued', 'running')
      and case when sqlc.arg(preview)::boolean then kind = 'preview'
               else report_id is not distinct from sqlc.narg(report_id)::uuid and kind in ('web', 'test', 'manual', 'telegram')
          end
);

-- name: LockPublicRunReport :one
select name, revision, dsl, active from reports where id = $1 and not archived for share;

-- name: StartPublicRun :one
insert into runs(id, kind, state, report_id, report_name, report_revision, started_at, deadline_at)
select sqlc.arg(id), 'public', 'running', sqlc.arg(report_id), sqlc.arg(report_name),
       sqlc.arg(report_revision), sqlc.arg(started_at), sqlc.arg(deadline_at)
where (select count(*) from runs where state = 'running' and kind <> 'cleanup') < sqlc.arg(concurrency)::bigint
  and not exists(select 1 from runs where state = 'queued')
returning *;
