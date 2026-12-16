-- name: InsertDeliveryIntent :execrows
insert into delivery_intents (id, run_id, recipient_id, target, artifact_ids)
select sqlc.arg(id), r.id, sqlc.narg(recipient_id), sqlc.arg(target), sqlc.arg(artifact_ids)
from runs r where r.id = sqlc.arg(run_id) and r.state = 'running'
for update of r;

-- name: FinishDeliveryIntent :execrows
update delivery_intents
set state = sqlc.arg(state), external_ids = sqlc.arg(external_ids),
    error_code = sqlc.narg(error_code), updated_at = statement_timestamp()
where id = sqlc.arg(id) and state = 'pending';

-- name: MarkPendingDeliveriesUnknown :exec
update delivery_intents
set state = 'unknown', error_code = 'delivery_unknown', updated_at = statement_timestamp()
where run_id = sqlc.arg(run_id) and state = 'pending';
