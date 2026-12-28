-- name: ListDatasetSchedules :many
select d.id, d.owner_id, v.version, (v.definition->'materialization'->>'cron')::text as expression
from datasets d
cross join lateral (
    select version, definition from dataset_versions
    where dataset_id=d.id order by version desc limit 1
) v
where not d.archived and d.owner_id is not null
    and v.definition->'materialization'->>'cron' is not null;

-- name: ClaimDatasetRefresh :execrows
insert into dataset_refresh_ticks(dataset_id, version, tick)
select d.id, sqlc.arg(version)::bigint, sqlc.arg(tick)::timestamptz
from datasets d
where d.id=sqlc.arg(dataset_id) and d.owner_id=sqlc.arg(owner_id) and not d.archived
    and exists (select from dataset_versions v where v.dataset_id=d.id
        and v.version=sqlc.arg(version) and v.published_at <= sqlc.arg(tick))
    and (select max(v.version) from dataset_versions v where v.dataset_id=d.id)=sqlc.arg(version)
on conflict (dataset_id, version) do update set tick=excluded.tick
where dataset_refresh_ticks.tick < excluded.tick;
