-- name: LockLibraryDashboards :many
select d.id
from dashboards d
left join lateral (
    select definition from dashboard_publications
    where dashboard_id=d.id order by version desc limit 1
) p on true
where not d.archived and (
    exists(select from json_array_elements(d.draft->'panels') as panel where panel->'library'->>'id'=sqlc.arg(panel_id)::text)
    or exists(select from json_array_elements(p.definition->'panels') as panel where panel->'library'->>'id'=sqlc.arg(panel_id)::text)
)
order by d.id for update of d;

-- name: PublishLibraryDashboard :exec
insert into dashboard_publications(dashboard_id, version, name, description, definition, dataset_ids, author_id)
select dashboard_id, version+1, name, description, sqlc.arg(document)::json,
       sqlc.arg(datasets)::uuid[], sqlc.arg(actor)::uuid
from dashboard_publications where dashboard_id=sqlc.arg(id)::uuid order by version desc limit 1;
