-- name: InsertAuditEvent :exec
insert into audit_events (actor_id, actor_login, actor_ip, method, action, object_type, object_key, result, details, request_id)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: ListAuditEvents :one
-- Keep the page and count predicates in sync. The bounded page can use the
-- created_at/id index without sorting a materialized copy of all matching rows.
with page as (
    select id, created_at, actor_id, actor_login, host(actor_ip) as actor_ip,
           method, action, object_type, object_key, result, details, request_id
    from audit_events
    where (sqlc.narg(actor_id)::uuid is null or actor_id = sqlc.narg(actor_id)::uuid)
      and created_at >= sqlc.arg(retention_cutoff)::timestamptz
      and (sqlc.narg(action)::text is null or action = sqlc.narg(action)::text)
      and (sqlc.narg(object_type)::text is null or object_type = sqlc.narg(object_type)::text)
      and (sqlc.narg(object_key)::text is null or object_key = sqlc.narg(object_key)::text)
      and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from)::timestamptz)
      and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to)::timestamptz)
    order by created_at desc, id desc
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select (
    select count(*)
    from audit_events
    where (sqlc.narg(actor_id)::uuid is null or actor_id = sqlc.narg(actor_id)::uuid)
      and created_at >= sqlc.arg(retention_cutoff)::timestamptz
      and (sqlc.narg(action)::text is null or action = sqlc.narg(action)::text)
      and (sqlc.narg(object_type)::text is null or object_type = sqlc.narg(object_type)::text)
      and (sqlc.narg(object_key)::text is null or object_key = sqlc.narg(object_key)::text)
      and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from)::timestamptz)
      and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to)::timestamptz)
)::bigint as total,
       coalesce(jsonb_agg(page order by page.created_at desc, page.id desc), '[]'::jsonb)::jsonb as items
from page;

-- name: DeleteExpiredAuditEvents :execrows
delete from audit_events where created_at < sqlc.arg(cutoff)::timestamptz;
