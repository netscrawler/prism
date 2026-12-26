-- name: ListObjectOwners :many
select id, login from accounts
where role in ('admin','editor') and not disabled and not ad_denied
order by login;

-- name: LockObjectOwner :one
select id from accounts
where id=$1 and role in ('admin','editor') and not disabled and not ad_denied
-- При удалении группы учётки могут блокироваться в обратном порядке.
for share skip locked;
