-- name: ListExplorations :one
with visible as (
    select e.id, e.owner_id, e.version, v.name, exploration_permission(e.id,sqlc.arg(actor)::uuid)::text as level
    from explorations e join exploration_versions v on (e.id,e.version)=(v.exploration_id,v.version)
), page as (
    select * from visible where level is not null order by name,id
    limit sqlc.arg(page_limit)::int offset sqlc.arg(page_offset)::int
)
select (select count(*) from visible where level is not null) as total,
    coalesce(json_agg(page order by page.name,page.id),'[]'::json)::json as items from page;

-- name: ListExplorationComments :one
select (
    select count(*) from exploration_comments c
    where c.exploration_id=v.exploration_id and c.version=v.version
) as total, (
    select coalesce(json_agg(page order by page.created_at,page.id),'[]'::json)
    from (
        select id, tab_id, step_id, text, author_id, created_at from exploration_comments c
        where c.exploration_id=v.exploration_id and c.version=v.version order by created_at,id
        limit sqlc.arg(page_limit)::int offset sqlc.arg(page_offset)::int
    ) page
)::json as items from exploration_versions v
where v.exploration_id=sqlc.arg(id)::uuid and v.version=sqlc.arg(version)::bigint
    and exploration_permission(v.exploration_id,sqlc.arg(actor)::uuid) is not null;

-- name: InsertExplorationComment :one
insert into exploration_comments(id, exploration_id, version, tab_id, step_id, text, author_id)
values ($1,$2,$3,$4,$5,$6,$7) returning created_at;
