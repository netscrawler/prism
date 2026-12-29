-- name: GetExplorationDraft :one
select document, revision from exploration_drafts where account_id=$1;

-- name: ExplorationDraftRevision :one
select coalesce((select revision from exploration_drafts where account_id=$1),1)::bigint as revision;

-- name: SaveExplorationDraft :one
with changed as (
    update exploration_drafts d set revision=d.revision+1, document=sqlc.arg(document)
    where d.account_id=sqlc.arg(account_id) and d.revision=sqlc.arg(revision)
    returning d.revision
), created as (
    insert into exploration_drafts(account_id, revision, document)
    select sqlc.arg(account_id), 2, sqlc.arg(document) where sqlc.arg(revision)::bigint=1
    on conflict do nothing returning revision
)
select revision from changed union all select revision from created;

-- name: CreateExploration :exec
insert into explorations(id, owner_id) values ($1,$2);

-- name: InsertExplorationVersion :exec
insert into exploration_versions(exploration_id,version,document,author_id,name) values ($1,$2,$3,$4,$5);

-- name: GetExploration :one
select e.owner_id, e.revision, v.version, v.document, exploration_permission(e.id,sqlc.arg(actor)::uuid)::text as level
from explorations e join exploration_versions v on v.exploration_id=e.id
where e.id=sqlc.arg(id) and v.version=coalesce(nullif(sqlc.arg(version)::bigint,0),e.version)
    and exploration_permission(e.id,sqlc.arg(actor)::uuid) is not null;

-- name: ListExplorationVersions :one
select e.version as total, (
    select coalesce(json_agg(page order by page.version desc),'[]'::json)
    from (
        select version, author_id, to_char(created_at at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') as created_at
        from exploration_versions
        where exploration_id=sqlc.arg(id)::uuid order by version desc
        limit sqlc.arg(page_limit)::int offset sqlc.arg(page_offset)::int
    ) page
)::json as items
from explorations e where e.id=sqlc.arg(id)::uuid
    and exploration_permission(e.id,sqlc.arg(actor)::uuid) is not null;

-- name: LockExploration :one
select id from explorations where id=$1 for update;

-- name: CheckExplorationAccess :one
select revision from explorations where id=sqlc.arg(id)
    and exploration_permission(id,sqlc.arg(actor)::uuid)>=sqlc.arg(required)::exploration_level;

-- name: AdvanceExploration :one
update explorations set revision=revision+1, version=version+sqlc.arg(increment)::bigint
where id=sqlc.arg(id) returning version;

-- name: GetExplorationAccess :one
select revision, jsonb_build_object(
    'users', array(select jsonb_build_object('id',account_id,'level',level)
                    from exploration_grants where exploration_id=e.id and account_id is not null order by account_id),
    'groups', array(select jsonb_build_object('id',group_id,'level',level)
                    from exploration_grants where exploration_id=e.id and group_id is not null order by group_id)
)::jsonb as grants
from explorations e where e.id=sqlc.arg(id) and exploration_permission(e.id,sqlc.arg(actor)::uuid)='manage';

-- name: ClearExplorationGrants :exec
delete from exploration_grants where exploration_id=$1;

-- name: InsertExplorationGrants :exec
insert into exploration_grants(exploration_id,account_id,group_id,level)
select sqlc.arg(id)::uuid,id,null,level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'users') as u(id uuid,level exploration_level)
union all
select sqlc.arg(id)::uuid,null,id,level from jsonb_to_recordset(sqlc.arg(input)::jsonb->'groups') as g(id uuid,level exploration_level);

-- name: LockExplorationAccounts :many
select id from accounts where id=any(sqlc.arg(ids)::uuid[]) and not disabled and not ad_denied
order by id for share;
