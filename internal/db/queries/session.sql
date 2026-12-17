-- name: CreateSession :exec
insert into sessions (id, account_id, token_hash, csrf_token, created_at, last_request_at, ip, user_agent)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: LockAccount :one
select id from accounts where id = $1 for update;

-- name: LockAccountForCredential :one
select source, role, disabled, ad_denied, ad_checked_at
from accounts where id = $1 for update;

-- name: LockActiveSession :one
select id from sessions where id = $1 and account_id = $2
  and last_request_at > sqlc.arg(idle_before) and created_at > sqlc.arg(created_before)
for update;

-- name: DeleteExpiredSessions :exec
delete from sessions
where account_id = @account_id and (last_request_at <= @idle_before or created_at <= @created_before);

-- name: DeleteStaleSessions :execrows
delete from sessions where last_request_at <= @idle_before or created_at <= @created_before;

-- name: DeleteSessionByTokenForAccount :exec
delete from sessions where token_hash = $1 and account_id = $2;

-- name: DeleteAccountSessions :execrows
delete from sessions where account_id = $1;

-- name: CountSessions :one
select count(*) from sessions where account_id = $1;

-- name: DeleteOldestSession :one
delete from sessions
where id = (select o.id from sessions o where o.account_id = $1 order by o.last_request_at, o.created_at, o.id limit 1)
returning id;

-- name: GetSessionByToken :one
select s.id, s.account_id, s.csrf_token, s.created_at, s.last_request_at,
       a.login, a.display_name, a.email, a.source, a.role, a.permissions, a.disabled, a.must_change_password,
       a.ad_denied, a.ad_checked_at, (a.telegram_id is not null)::boolean as telegram_linked
from sessions s join accounts a on a.id = s.account_id
where s.token_hash = $1;

-- name: TouchSession :exec
update sessions set last_request_at = $2 where id = $1;

-- name: DeleteSession :execrows
delete from sessions where id = $1 and account_id = $2;

-- name: ListSessions :many
select id, created_at, last_request_at, ip, user_agent
from sessions where account_id = $1
order by last_request_at desc, id;
