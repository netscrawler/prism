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
       coalesce(a.size_bytes, 0)::bigint as size_bytes, a.expires_at
from runs j
join reports r on r.id = j.report_id
left join artifacts a on a.run_id = j.id and a.id = sqlc.arg(artifact_id)::uuid
    and j.state not in ('queued', 'running', 'skipped')
where j.id = sqlc.arg(run_id)::uuid
  and j.author_id = sqlc.arg(account_id)::uuid
  and not r.archived
  and (sqlc.arg(privileged)::boolean or
       (j.kind in ('web', 'lk') and report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg(account_id)::uuid)));

-- name: ListExpiredArtifacts :many
select a.id, a.run_id, a.size_bytes
from artifacts a
where a.expires_at <= statement_timestamp()
  and not exists (
    select 1 from runs r where r.id = a.run_id and r.state in ('queued', 'running')
  );

-- name: DeleteArtifact :exec
delete from artifacts where id = $1;

-- name: SetRunArtifactExpiry :exec
update artifacts set expires_at = $1 where run_id = $2;

-- name: ListArtifactPaths :many
select id, run_id from artifacts;

-- name: ListActiveArtifactWorkdirs :many
select id from runs where state in ('queued', 'running');
