-- name: InsertDatasetResult :exec
insert into dataset_results(dataset_id, version, table_name, plan_key, file_id, checksum)
values ($1, $2, $3, $4, $5, $6);

-- name: CurrentDatasetResult :one
select * from dataset_results where plan_key = $1 order by id desc limit 1;

-- name: FailDatasetRefresh :exec
update dataset_results set refresh_failed=true
where id in (
    select max(r.id) from dataset_results r
    where r.dataset_id=sqlc.arg(dataset_id) and r.version=sqlc.arg(version)
      and (sqlc.arg(plan_key)::text='' or r.plan_key=sqlc.arg(plan_key))
    group by r.plan_key
);
