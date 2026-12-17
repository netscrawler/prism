-- name: TryLockExecutorForMaintenance :one
-- Uses the same key as TryLockRunExecutor until the maintenance transaction ends.
select pg_try_advisory_xact_lock(1381322323, 3);

-- name: RevokeRestoredCredentials :exec
with deleted_sessions as (
    delete from sessions
), revoked_tokens as (
    update api_tokens set revoked_at = statement_timestamp()
    where revoked_at is null
), revoked_links as (
    update public_links set revoked_at = statement_timestamp(), revoke_reason = 'after_restore'
    where revoked_at is null
)
delete from telegram_link_codes;

-- name: CancelRestoredQueuedRuns :exec
update runs set state = 'cancelled', finished_at = clock_timestamp(),
                error_code = 'cancelled', error_message = 'Запуск отменён после восстановления БД.'
where state = 'queued';
