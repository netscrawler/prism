-- name: InsertDatasetResult :exec
insert into dataset_results(dataset_id, version, table_name, plan_key, file_id, checksum)
values ($1, $2, $3, $4, $5, $6);

-- name: CurrentDatasetResult :one
select * from dataset_results where plan_key = $1 order by id desc limit 1;
