-- name: ReserveArtifactStorage :one
update storage_usage
set used_bytes = used_bytes + sqlc.arg(size_bytes)::bigint
where id = 1 and used_bytes <= sqlc.arg(max_bytes)::bigint - sqlc.arg(size_bytes)::bigint
returning used_bytes;

-- name: LockArtifactStorage :one
select used_bytes from storage_usage where id = 1 for update;

-- name: ArtifactStorageUsedBytes :one
select used_bytes from storage_usage where id = 1;

-- name: ReleaseArtifactStorage :one
update storage_usage
set used_bytes = used_bytes - sqlc.arg(size_bytes)::bigint
where id = 1
returning used_bytes;

-- name: InsertArtifact :exec
insert into artifacts (id, run_id, export_node, format, name, content_type, size_bytes, expires_at)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetRunArtifact :one
select * from artifacts where run_id = $1 and id = $2;

-- name: GetRunArtifactForDownload :one
select j.state, a.id, coalesce(a.name, '')::text as name,
       coalesce(a.content_type, '')::text as content_type,
       coalesce(a.size_bytes, 0)::bigint as size_bytes, a.expires_at,
       coalesce(j.kind = 'preview' and j.state = 'succeeded' and j.id = sqlc.arg(artifact_id)::uuid
           and j.finished_at + interval '1 hour' <= statement_timestamp(), false)::boolean as preview_expired
from runs j
left join reports r on r.id = j.report_id
left join artifacts a on a.run_id = j.id and a.id = sqlc.arg(artifact_id)::uuid
    and j.state not in ('queued', 'running', 'skipped')
    and (j.kind <> 'preview' or j.state = 'succeeded')
where j.id = sqlc.arg(run_id)::uuid
  and (j.state in ('queued', 'running') or j.finished_at is null
       or j.finished_at >= sqlc.arg(retention_cutoff)::timestamptz)
  and j.kind <> 'view'
  and j.author_id = sqlc.arg(account_id)::uuid
  and case when j.kind = 'preview' then sqlc.arg(privileged)::boolean
           when j.kind = 'test' and j.report_id is null then sqlc.arg(privileged)::boolean
           else not r.archived and (sqlc.arg(privileged)::boolean or
                (j.kind in ('web', 'telegram') and report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg(account_id)::uuid)))
      end;

-- name: ListExpiredArtifacts :many
select a.id, a.run_id, a.size_bytes
from artifacts a
where a.expires_at <= statement_timestamp()
  and (not sqlc.arg(live_only)::boolean or exists (
    select 1 from live_results l where l.run_id = a.run_id
  ))
  and not exists (
    select 1 from runs r where r.id = a.run_id and r.state in ('queued', 'running')
  );

-- name: DeleteArtifact :exec
delete from artifacts where id = $1;

-- name: SetRunArtifactExpiry :exec
update artifacts a
set expires_at = case when r.kind = 'preview' then sqlc.arg(preview_expires_at)::timestamptz
                      else sqlc.arg(expires_at)::timestamptz end
from runs r where a.run_id = r.id and a.run_id = sqlc.arg(run_id)::uuid and r.kind <> 'view';

-- name: ListArtifactPaths :many
select id, run_id from artifacts;

-- name: ListActiveArtifactWorkdirs :many
select id from runs where state in ('queued', 'running');

-- name: GetPreviewForRender :one
select r.snapshot, coalesce(a.size_bytes, 0)::bigint as size_bytes, a.expires_at,
       (r.finished_at + interval '1 hour' <= statement_timestamp())::boolean as expired
from runs r
left join artifacts a on a.run_id = r.id and a.id = r.id
    and a.format = 'json' and a.export_node = sqlc.arg(node_id)::text
where r.id = sqlc.arg(run_id)::uuid and r.kind = 'preview' and r.state = 'succeeded'
    and r.author_id = sqlc.arg(account_id)::uuid
    and r.snapshot->>'preview_node' = sqlc.arg(node_id)::text
    and r.finished_at >= sqlc.arg(retention_cutoff)::timestamptz;
