-- name: ListHome :many
select h.report_id, h.node_id, h.pinned, (h.visit is not null)::boolean as recent,
       t.title::text as title, t.report_title::text as report_title
from home_items h
cross join lateral home_target(h.account_id, h.report_id, h.node_id) t
where h.account_id = $1
order by h.visit desc nulls last, h.report_id, h.node_id;

-- name: UpdateHome :one
select update_home(sqlc.arg(account_id)::uuid, sqlc.arg(report_id)::uuid,
                   sqlc.arg(node_id)::text, sqlc.narg(pinned)::boolean)::boolean as updated;
