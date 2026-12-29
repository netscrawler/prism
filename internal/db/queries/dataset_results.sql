-- name: InsertDatasetResult :exec
insert into dataset_results(dataset_id, version, table_name, plan_key, file_id, checksum, last_value, base_id, size_bytes, created_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, coalesce(sqlc.narg(created_at)::timestamptz, clock_timestamp()));

-- name: CurrentDatasetResult :one
select * from dataset_results where plan_key = $1 order by id desc limit 1;

-- name: FailDatasetRefresh :exec
update dataset_results set refresh_failed=true
where (sqlc.narg(base_id)::bigint is null or id<=sqlc.narg(base_id)) and id in (
    select max(r.id) from dataset_results r
    where r.dataset_id=sqlc.arg(dataset_id) and r.version=sqlc.arg(version)
      and (sqlc.arg(plan_key)::text='' or r.plan_key=sqlc.arg(plan_key))
    group by r.plan_key
);

-- name: DatasetResultLimit :one
select coalesce(max(id), 0)::bigint from dataset_results
where dataset_id=$1 and version=$2;

-- name: LockDatasetResults :one
-- При REPEATABLE READ одного FOR UPDATE недостаточно: ожидающий писатель
-- должен откатиться, если его снимок не видит предыдущую запись.
update datasets set revision=revision where id=$1 returning revision;

-- name: RetainedDatasetResults :many
select * from dataset_results r
where r.plan_key=sqlc.arg(plan_key)
  and (sqlc.narg(result_id)::bigint is null or r.id=sqlc.narg(result_id))
  and (sqlc.arg(max_age)::bigint=0 or r.created_at>statement_timestamp()-sqlc.arg(max_age)*interval '1 second'
       or r.id=(select max(d.id) from dataset_results d where d.plan_key=sqlc.arg(plan_key)))
order by r.id desc;

-- name: PruneDatasetResults :many
with history as (
    select r.id, r.created_at, row_number() over(order by r.id desc) as position
    from dataset_results r where r.plan_key=sqlc.arg(plan_key)
)
delete from dataset_results d using history h
where d.id=h.id and h.position>1 and (
    (sqlc.arg(max_versions)::bigint>0 and h.position>sqlc.arg(max_versions))
    or (sqlc.arg(max_age)::bigint>0 and h.created_at<=statement_timestamp()-sqlc.arg(max_age)*interval '1 second')
) returning d.file_id;
