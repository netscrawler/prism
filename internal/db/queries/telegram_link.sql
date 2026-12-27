-- name: LockAccountForTelegramLink :one
select telegram_id, disabled, must_change_password, source, role, ad_denied, ad_checked_at, revision
from accounts where id = $1 for update;

-- name: LockTelegramLinkAccounts :many
-- Lock both accounts in one order for concurrent administrative unlinks.
select id, revision from accounts
where id in (sqlc.arg(actor_id), sqlc.arg(target_id))
order by id for update;

-- name: CountTelegramLinkIssues :one
select count(*) from telegram_link_issues
where account_id = $1 and issued_at > statement_timestamp() - interval '1 hour';

-- name: InsertTelegramLinkIssue :exec
insert into telegram_link_issues (account_id, issued_at)
values ($1, statement_timestamp());

-- name: DeleteStaleTelegramLinkIssues :execrows
delete from telegram_link_issues
where issued_at <= statement_timestamp() - interval '1 hour';

-- name: DeleteExpiredTelegramLinkCodes :execrows
delete from telegram_link_codes where expires_at <= statement_timestamp();

-- name: UpsertTelegramLinkCode :one
insert into telegram_link_codes (account_id, code_hash, expires_at, created_at)
values ($1, $2, statement_timestamp() + interval '10 minutes', statement_timestamp())
on conflict (account_id) do update
set code_hash = excluded.code_hash, expires_at = excluded.expires_at, created_at = excluded.created_at
returning expires_at;

-- name: LockAccountByTelegramLinkCode :one
-- Account writes take this lock before touching codes, including password changes.
select a.id, a.telegram_id, a.disabled, a.must_change_password, a.source, a.role, a.ad_denied, a.ad_checked_at, a.login
from telegram_link_codes c join accounts a on a.id = c.account_id
where c.code_hash = $1 and c.expires_at > statement_timestamp()
for update of a;

-- name: ConsumeTelegramLinkCode :one
delete from telegram_link_codes
where account_id = $1 and code_hash = $2 and expires_at > statement_timestamp()
returning account_id;

-- name: SetAccountTelegramID :execrows
with superseded as (
    delete from telegram_queued_deliveries d using runs r
    where r.id = d.run_id and r.author_id = $1
)
update accounts set telegram_id = $2, revision = revision + 1
where accounts.id = $1 and telegram_id is null;

-- name: ClearAccountTelegramID :execrows
with revoked as (
    delete from telegram_queued_deliveries d using runs r
    where r.id = d.run_id and r.author_id = $1
)
update accounts set telegram_id = null, revision = revision + 1
where accounts.id = $1 and telegram_id is not null;

-- name: DeleteTelegramLinkCodes :execrows
delete from telegram_link_codes where account_id = $1;

-- name: GetAccountByTelegramID :one
select id, login, source, role, permissions, disabled, ad_denied, ad_checked_at, must_change_password
from accounts where telegram_id = sqlc.arg('telegram_id')::bigint;

-- name: ListAdminTelegramIDs :many
select coalesce(telegram_id, 0)::bigint as telegram_id
from accounts
where role = 'admin' and telegram_id is not null and not disabled and not ad_denied
    and (source = 'local' or ad_checked_at >= sqlc.arg('ldap_cutoff')::timestamptz);

-- name: QueuedBeforeTelegramReset :one
select exists (
    select 1 from telegram_queued_deliveries d
    join runs r on r.id = d.run_id
    join accounts a on a.id = r.author_id
    where r.id = sqlc.arg(run_id) and a.id = sqlc.arg(author_id)
      and r.state in ('queued','running') and a.telegram_id is null
      and r.snapshot->>'telegram_chat_id' = sqlc.arg(chat_id)::bigint::text
);
