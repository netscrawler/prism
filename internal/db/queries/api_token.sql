-- name: CreateAPIToken :exec
insert into api_tokens (id, account_id, name, token_hash, prefix, created_at, expires_at)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: CountActiveAPITokens :one
select count(*) from api_tokens
where account_id = @account_id and revoked_at is null and expires_at > @now;

-- name: GetAPITokenByHash :one
select t.id, t.account_id, t.expires_at, t.last_used_at, t.revoked_at,
       a.login, a.display_name, a.email, a.source, a.role, a.permissions, a.disabled, a.must_change_password,
       a.ad_denied, a.ad_checked_at, (a.telegram_id is not null)::boolean as telegram_linked
from api_tokens t join accounts a on a.id = t.account_id
where t.token_hash = $1;

-- name: TouchAPIToken :exec
update api_tokens set last_used_at = $2 where id = $1;

-- name: ListAPITokens :many
select id, name, prefix, created_at, expires_at, last_used_at
from api_tokens where account_id = $1 and revoked_at is null
order by created_at desc, id;

-- name: GetAPITokenForAccount :one
select id, revoked_at from api_tokens where id = $1 and account_id = $2;

-- name: RevokeAPIToken :execrows
update api_tokens set revoked_at = $3 where id = $1 and account_id = $2 and revoked_at is null;

-- name: RevokeAllAPITokens :execrows
update api_tokens set revoked_at = $2 where account_id = $1 and revoked_at is null;

-- name: DeleteStaleAPITokens :execrows
delete from api_tokens where expires_at < @before or revoked_at < @before;
