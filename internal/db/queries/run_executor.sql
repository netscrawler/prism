-- name: TryLockRunExecutor :one
select pg_try_advisory_lock(1381322323, 3);

-- name: InterruptStaleRunningRuns :many
update runs
set state = 'interrupted', finished_at = clock_timestamp(), error_code = 'process_restarted',
    error_message = 'Исполнение прервано перезапуском процесса.'
where state = 'running'
returning *;
