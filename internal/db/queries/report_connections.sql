-- name: CreateDraftConnection :execrows
insert into report_connections (connection_id,display_name,report_id,draft_id,author_id)
select sqlc.arg(connection_id)::uuid,sqlc.arg(display_name)::text,sqlc.narg(report_id)::uuid,
       sqlc.arg(draft_id)::uuid,sqlc.arg(actor)::uuid
where sqlc.narg(report_id)::uuid is null or exists (
    select from reports where id=sqlc.narg(report_id)::uuid and not archived
        and (report_permissions(id,sqlc.arg(actor)::uuid) & 5)=5 for share
);

-- name: CheckConnectionScope :one
select exists (
    select from connections c where c.name=sqlc.arg(name)
      and connection_in_scope(c.id,sqlc.narg(report_id)::uuid,sqlc.narg(draft_id)::uuid,
                              sqlc.arg(actor)::uuid,sqlc.arg(execution)::boolean)
      and (not sqlc.arg(require_use)::boolean or (source_permissions(c.id,sqlc.arg(actor)::uuid) & 2)<>0)
);

-- name: BindDraftConnections :exec
update report_connections b set report_id=sqlc.arg(target_id)::uuid,draft_id=null
from connections c
where c.id=b.connection_id and c.name=any(sqlc.arg(names)::text[])
    and b.report_id is not distinct from sqlc.narg(report_id)::uuid
    and b.author_id=sqlc.arg(actor)::uuid and b.draft_id=sqlc.arg(draft_id)::uuid
    and b.active_at > now() - interval '24 hours';

-- name: TouchDraftConnections :exec
update report_connections set active_at=now()
where author_id=sqlc.arg(actor)::uuid and draft_id=sqlc.arg(draft_id)::uuid
    and report_id is not distinct from sqlc.narg(report_id)::uuid
    and active_at > now() - interval '24 hours';

-- name: DiscardDraftConnections :exec
delete from connections where id in (
    select connection_id from report_connections
    where author_id=sqlc.arg(actor)::uuid and draft_id=sqlc.arg(draft_id)::uuid
        and report_id is not distinct from sqlc.narg(report_id)::uuid
    for update
);

-- name: DeleteExpiredDraftConnections :exec
delete from connections where id in (
    select connection_id from report_connections
    where draft_id is not null and active_at <= now() - interval '24 hours'
    for update skip locked
);
