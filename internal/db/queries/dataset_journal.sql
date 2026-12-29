-- name: RecordDatasetRun :one
with recorded as (
    insert into runs(id,kind,state,dataset_id,dataset_version,dataset_name,created_at,started_at,finished_at,error_code)
    select sqlc.arg(id),'dataset',sqlc.arg(state),v.dataset_id,v.version,v.name,
           sqlc.arg(started_at),sqlc.arg(started_at),sqlc.arg(finished_at),sqlc.narg(error_code)
    from dataset_versions v where v.dataset_id=sqlc.arg(dataset_id) and v.version=sqlc.arg(version)
    returning dataset_id,dataset_version,state,started_at
), failed as (
    insert into dataset_failures(dataset_id,version,plan_key,started_at)
    select dataset_id,dataset_version,sqlc.arg(plan_key)::text,started_at from recorded where state='failed'
    on conflict (dataset_id,version,plan_key) do update
    set started_at=greatest(dataset_failures.started_at,excluded.started_at)
), recovered as (
    delete from dataset_failures f using recorded r
    where r.state='succeeded' and f.dataset_id=r.dataset_id and f.version=r.dataset_version
      and f.plan_key=sqlc.arg(plan_key)
    returning f.dataset_id
)
select exists(select from recovered) as recovered;

-- name: ClaimStaleDatasets :many
-- Общий сбой материализации затрагивает только результаты до начала обновления.
with claimed as (
    update dataset_results r set stale_notified=true
    from dataset_failures f join dataset_versions v using(dataset_id,version)
    join datasets d on d.id=f.dataset_id
    where r.dataset_id=f.dataset_id and r.version=f.version and not d.archived
      and (f.plan_key='' or f.plan_key=r.plan_key)
      and r.created_at<=f.started_at and not r.stale_notified
      and not exists(select from dataset_results n where n.plan_key=r.plan_key and n.id>r.id)
      and r.created_at + coalesce(v.definition->'cache'->>'max_age_seconds',
                                  v.definition->'materialization'->>'max_age_seconds')::bigint * interval '1 second' <= sqlc.arg(tick)::timestamptz
    returning r.dataset_id
)
select distinct dataset_id from claimed;
