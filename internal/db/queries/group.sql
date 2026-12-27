-- group.sql
-- Access groups and account-group membership (users admin).

-- name: CreateAccessGroup :one
insert into access_groups (id, name, name_norm, description)
values ($1, $2, $3, $4)
returning id, name, name_norm, created_at, revision, description;

-- name: GetAccessGroupByID :one
select id, name, name_norm, created_at, revision, description
from access_groups where id = $1;

-- name: GetAccessGroupIDByNameNorm :one
select id from access_groups where name_norm = $1;

-- name: UpdateAccessGroup :one
update access_groups
set name      = $2,
    name_norm = $3,
    description = $5,
    revision  = revision + 1
where id = $1 and revision = $4
returning id, name, name_norm, created_at, revision, description;

-- name: DeleteAccessGroup :execrows
delete from access_groups where id = $1;

-- name: LockAccessGroupForDelete :exec
select id from access_groups where id = $1 for update;

-- name: LockAccessGroupIDs :many
select id from access_groups where id = any(sqlc.arg(ids)::uuid[]) for key share;

-- name: ListAccessGroups :many
select id, name, name_norm, created_at, revision, description
from access_groups
order by name_norm;

-- name: ListSessionGroups :many
select g.id, g.name, g.description
from account_groups ag
join access_groups g on g.id = ag.group_id
where ag.account_id = $1
order by g.name_norm;

-- name: ListAccountGroups :many
select g.id, g.name
from account_groups ag
join access_groups g on g.id = ag.group_id
where ag.account_id = $1
order by g.name_norm;

-- name: ListAccountGroupsForAccounts :many
select ag.account_id, g.id, g.name
from account_groups ag
join access_groups g on g.id = ag.group_id
where ag.account_id = any(sqlc.arg(account_ids)::uuid[])
order by ag.account_id, g.name_norm;

-- name: DeleteAccountGroups :exec
delete from account_groups where account_id = $1;

-- name: AddAccountGroup :exec
insert into account_groups (account_id, group_id) values ($1, $2);

-- name: ListGroupAccountIDs :many
select account_id from account_groups where group_id = $1 order by account_id;

-- name: BumpAccountsRevision :execrows
update accounts set revision = revision + 1 where id = any(sqlc.arg('account_ids')::uuid[]);

-- name: BumpReportsRevisionForGroup :exec
update reports as r set revision = r.revision + 1
where exists (
    select 1 from report_access_groups rg
    where rg.report_id = r.id and rg.group_id = sqlc.arg('group_id')::uuid
) or exists (
    select 1 from report_alert_groups rg
    where rg.report_id = r.id and rg.group_id = sqlc.arg('group_id')::uuid
);

-- name: LockGroupAccounts :many
select id, source, revision from accounts
where id = any(sqlc.arg(ids)::uuid[])
order by id for update;

-- name: ApplyGroupMembers :many
with added as (
    insert into account_groups (account_id, group_id)
    select unnest(sqlc.arg(add_ids)::uuid[]), sqlc.arg(group_id)::uuid
    on conflict (account_id, group_id) do nothing
    returning account_id
), removed as (
    delete from account_groups
    where group_id = sqlc.arg(group_id)::uuid and account_id = any(sqlc.arg(remove_ids)::uuid[])
    returning account_id
)
select account_id, true as member from added
union all
select account_id, false as member from removed;
