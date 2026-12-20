-- name: CreateAccount :one
insert into accounts (id, login, display_name, email, source, role, password_hash, permissions, must_change_password)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
returning id;

-- name: GetAccountByLogin :one
-- Inspect local priority without holding a row lock during the LDAP request.
select id, source, disabled from accounts where login = $1;

-- name: GetAccountByLoginForUpdate :one
select id, login, display_name, email, role, source, permissions, password_hash, must_change_password, failed_logins, locked_until, disabled,
       (telegram_id is not null)::boolean as telegram_linked
from accounts where login = $1 for update;

-- name: GetAccountByIDForUpdate :one
select id, login, display_name, email, role, source, permissions, password_hash, must_change_password, failed_logins, locked_until, disabled,
       (telegram_id is not null)::boolean as telegram_linked
from accounts where id = $1 for update;

-- name: ChangeAccountPassword :exec
update accounts set password_hash = $2, must_change_password = false where id = $1;

-- name: ResetAccountPassword :exec
update accounts set password_hash = $2, must_change_password = true, failed_logins = 0, locked_until = null where id = $1;

-- name: RecordLoginFailure :exec
update accounts set failed_logins = $2, locked_until = $3 where id = $1;

-- name: RecordLoginSuccess :exec
update accounts set failed_logins = 0, locked_until = null, last_login_at = $2 where id = $1;

-- users admin queries: paged listing, If-Match edits, locking and deletion.

-- name: ListAccounts :many
select id, login, display_name, email, source, role, permissions, disabled,
       must_change_password, failed_logins, locked_until, last_login_at, created_at, revision,
       (telegram_id is not null)::boolean as telegram_linked
from accounts
where (sqlc.narg('q')::text is null
       or login ilike '%' || sqlc.narg('q')::text || '%'
       or display_name ilike '%' || sqlc.narg('q')::text || '%'
       or email ilike '%' || sqlc.narg('q')::text || '%')
  and (sqlc.narg('source')::text is null or source = sqlc.narg('source')::text)
  and (sqlc.narg('role')::text is null or role = sqlc.narg('role')::text)
  and (sqlc.narg('disabled')::boolean is null or disabled = sqlc.narg('disabled')::boolean)
order by login
limit sqlc.arg('limit') offset sqlc.arg('offset');

-- name: CountAccounts :one
select count(*)
from accounts
where (sqlc.narg('q')::text is null
       or login ilike '%' || sqlc.narg('q')::text || '%'
       or display_name ilike '%' || sqlc.narg('q')::text || '%'
       or email ilike '%' || sqlc.narg('q')::text || '%')
  and (sqlc.narg('source')::text is null or source = sqlc.narg('source')::text)
  and (sqlc.narg('role')::text is null or role = sqlc.narg('role')::text)
  and (sqlc.narg('disabled')::boolean is null or disabled = sqlc.narg('disabled')::boolean);

-- name: GetAccountByID :one
select id, login, display_name, email, source, role, permissions, disabled,
       must_change_password, failed_logins, locked_until, last_login_at, created_at, revision,
       (telegram_id is not null)::boolean as telegram_linked
from accounts where id = $1;

-- name: GetAccountRevision :one
select revision from accounts where id = $1;

-- name: UpdateAccountByAdmin :one
update accounts
set display_name = $2,
    email        = $3,
    role         = $4,
    permissions  = $5,
    disabled     = $6,
    revision     = revision + 1
where id = $1 and revision = $7
returning revision;

-- name: DeleteAccount :execrows
delete from accounts where id = $1;

-- name: UnlockAccount :exec
update accounts set failed_logins = 0, locked_until = null where id = $1;

-- name: SetAdminMutationIsolation :exec
-- После ожидания блокировки пересчёт должен видеть коммит предыдущего администратора.
set transaction isolation level read committed;

-- name: LockEnabledLocalAdmins :exec
-- Целевые строки уже заблокированы. Общая блокировка сериализует понижения
-- и удаления без встречного захвата строк других администраторов.
select pg_advisory_xact_lock(1381322323, 4);

-- name: CountEnabledLocalAdmins :one
select count(*) from accounts where source = 'local' and role = 'admin' and not disabled;

-- LDAP identity and tombstones.

-- name: LockLDAPGUID :exec
-- 0x4C444150 ("LDAP") separates first-login locks from other advisory locks.
select pg_advisory_xact_lock(1279541584, hashtext($1::uuid::text));

-- name: GetLDAPAccountByGUIDForUpdate :one
select id, login, display_name, email, role, permissions, disabled, object_guid, dn, ad_groups, ad_checked_at,
       (telegram_id is not null)::boolean as telegram_linked
from accounts where source = 'ldap' and object_guid = $1 for update;

-- name: CreateLDAPAccount :one
insert into accounts (id, login, display_name, email, source, object_guid, dn, ad_groups, ad_checked_at,
                      role, permissions, ad_denied)
values ($1, $2, $3, $4, 'ldap', $5, $6, $7, $8, $9, $10, $11)
returning id;

-- name: UpdateLDAPAccount :exec
update accounts
set login = sqlc.arg('login'), display_name = sqlc.arg('display_name'), email = sqlc.arg('email'),
    dn = sqlc.narg('dn'), ad_groups = sqlc.arg('ad_groups'), ad_checked_at = sqlc.arg('ad_checked_at'),
    role = sqlc.arg('role'), permissions = sqlc.arg('permissions'), ad_denied = sqlc.arg('ad_denied'),
    revision = revision + case
      when sqlc.arg('groups_changed')::boolean
        or (login, display_name, email, dn, role, permissions, ad_denied) is distinct from
           (sqlc.arg('login'), sqlc.arg('display_name'), sqlc.arg('email'), sqlc.narg('dn'),
            sqlc.arg('role'), sqlc.arg('permissions'), sqlc.arg('ad_denied'))
      then 1 else 0 end
where id = sqlc.arg('id') and source = 'ldap';

-- name: ListLDAPAccountsForMappingUpdate :many
select id, role, permissions, ad_groups, ad_denied
from accounts where source = 'ldap' order by id for update;

-- name: UpdateLDAPAccountRights :exec
update accounts
set role = $2, permissions = $3, ad_denied = $4, revision = revision + 1
where id = $1 and source = 'ldap';

-- name: ListLDAPAccountsForSync :many
select a.id, a.object_guid, a.revision, a.ad_checked_at,
       m.revision as mappings_revision
from accounts a cross join ldap_mappings_revision m
where a.source = 'ldap' and m.singleton
  and (exists (select 1 from sessions s where s.account_id = a.id
              and s.last_request_at > sqlc.arg('idle_before')::timestamptz
              and s.created_at > sqlc.arg('created_before')::timestamptz)
       or exists (select 1 from api_tokens t where t.account_id = a.id
                  and t.revoked_at is null and t.expires_at > sqlc.arg('now')::timestamptz)
       or exists (select 1 from runs r where r.author_id = a.id and r.state in ('queued', 'running')))
order by a.id;

-- name: LockLDAPAccountForSync :one
select revision, ad_checked_at, role, permissions, ad_denied, login
from accounts where id = $1 and source = 'ldap' for update;

-- name: UpdateLDAPAccountFromSync :exec
update accounts
set ad_groups = sqlc.arg('ad_groups'), ad_checked_at = sqlc.arg('ad_checked_at'),
    role = sqlc.arg('role'), permissions = sqlc.arg('permissions'), ad_denied = sqlc.arg('ad_denied'),
    login = coalesce(sqlc.narg('login'), login),
    display_name = coalesce(sqlc.narg('display_name'), display_name),
    email = coalesce(sqlc.narg('email'), email), dn = coalesce(sqlc.narg('dn'), dn),
    revision = revision + case
      when sqlc.arg('groups_changed')::boolean or (role, permissions, ad_denied) is distinct from
           (sqlc.arg('role'), sqlc.arg('permissions'), sqlc.arg('ad_denied'))
        or (login, display_name, email, dn) is distinct from
           (coalesce(sqlc.narg('login'), login), coalesce(sqlc.narg('display_name'), display_name),
            coalesce(sqlc.narg('email'), email), coalesce(sqlc.narg('dn'), dn))
      then 1 else 0 end
where id = sqlc.arg('id') and source = 'ldap';

-- name: GetLDAPAccountForDeletion :one
select object_guid, login from accounts where id = $1 and source = 'ldap' for update;

-- name: CreateLDAPTombstone :exec
insert into ldap_tombstones (id, object_guid, login, deleted_by)
values ($1, $2, $3, $4)
on conflict (object_guid) do nothing;

-- name: HasLDAPTombstone :one
select exists(select 1 from ldap_tombstones where object_guid = $1);

-- name: ListLDAPTombstones :many
select id, object_guid, login, deleted_at, deleted_by
from ldap_tombstones
order by deleted_at desc, id desc
limit $1 offset $2;

-- name: CountLDAPTombstones :one
select count(*) from ldap_tombstones;

-- name: DeleteLDAPTombstone :execrows
delete from ldap_tombstones where id = $1;

-- name: LockAccountForMutation :one
select role, source, permissions, disabled, must_change_password, ad_denied, ad_checked_at
from accounts where id = $1 for share;
