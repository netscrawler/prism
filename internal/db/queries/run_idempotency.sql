-- name: LockRunIdempotencyKey :exec
select pg_advisory_xact_lock($1::bigint);

-- name: ActiveRunIdempotencyKey :one
select run_id, fingerprint
from idempotency_keys
where account_id = $1 and key = $2
  and created_at > statement_timestamp() - interval '24 hours';

-- name: SaveRunIdempotencyKey :execrows
insert into idempotency_keys (account_id, key, fingerprint, run_id, created_at)
values ($1, $2, $3, $4, statement_timestamp())
on conflict (account_id, key) do update
set fingerprint = excluded.fingerprint, run_id = excluded.run_id, created_at = excluded.created_at
where idempotency_keys.created_at <= excluded.created_at - interval '24 hours';

-- name: DeleteExpiredRunIdempotencyKeys :exec
delete from idempotency_keys where created_at <= statement_timestamp() - interval '24 hours';
