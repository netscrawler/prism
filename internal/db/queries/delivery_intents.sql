-- name: InsertDeliveryIntent :execrows
insert into delivery_intents (id, run_id, recipient_id, target, artifact_ids)
select sqlc.arg(id), r.id, sqlc.narg(recipient_id), sqlc.arg(target), sqlc.arg(artifact_ids)
from runs r where r.id = sqlc.arg(run_id) and r.state = 'running'
for update of r;

-- name: FinishDeliveryIntent :one
with changed as (
    update delivery_intents as intent
    set state = sqlc.arg(state), external_ids = sqlc.arg(external_ids),
        error_code = sqlc.narg(error_code), updated_at = statement_timestamp()
    where intent.id = sqlc.arg(intent_id) and intent.state = 'pending'
    returning intent.run_id
), obligations as (
    insert into delete_obligations (id, channel, chat_id, thread_id, message_id, due_at, source_run_id)
    select item.id, item.channel, item.chat_id, item.thread_id, item.message_id, item.due_at, changed.run_id
    from changed cross join jsonb_to_recordset(sqlc.arg(obligations)::jsonb)
        as item(id uuid, channel text, chat_id bigint, thread_id integer, message_id text, due_at timestamptz)
    on conflict (source_run_id, channel, chat_id, message_id) do nothing
)
select count(*) from changed;

-- name: MarkPendingDeliveriesUnknown :exec
update delivery_intents
set state = 'unknown', error_code = 'delivery_unknown', updated_at = statement_timestamp()
where run_id = sqlc.arg(run_id) and state = 'pending';
