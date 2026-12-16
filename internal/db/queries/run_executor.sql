-- name: TryLockRunExecutor :one
select pg_try_advisory_lock(1381322323, 3);

-- name: HoldsRunExecutor :one
select exists (
    select from pg_catalog.pg_locks
    where locktype = 'advisory'
      and database = (select oid from pg_catalog.pg_database where datname = current_database())
      and classid = 1381322323 and objid = 3 and objsubid = 2
      and mode = 'ExclusiveLock' and granted and pid = sqlc.arg(lease_pid)::bigint
);

-- name: InterruptStaleRunningRuns :many
update runs
set state = 'interrupted', finished_at = clock_timestamp(), error_code = 'process_restarted',
    error_message = 'Исполнение прервано перезапуском процесса.'
where state = 'running'
returning *;
