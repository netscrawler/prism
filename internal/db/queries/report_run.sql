-- name: LastReportRunStatus :one
select prev.state
from runs prev
join runs current on current.id = sqlc.arg(current_id)
where prev.report_id = current.report_id and prev.kind in ('cron', 'manual')
  and (prev.finished_at, prev.id) < (current.finished_at, current.id)
  and prev.state <> 'cancelled'
  and (prev.state <> 'skipped' or coalesce(prev.skip_reason, '') not in ('duplicate', 'busy', 'queue_full'))
order by prev.finished_at desc, prev.id desc
limit 1;

-- name: LastReportRunSuccessHash :one
select d.hash from reports r left join dedup_state d on d.report_id = r.id
where r.name = $1 for update of r;

-- name: ListReportRuns :many
select id, report_name, kind, state, skip_reason, error_code, error_message, snapshot,
       created_at, started_at, finished_at
from runs
where report_id = (select id from reports where name = sqlc.arg(report_name) and not archived
                   and report_permissions(id,sqlc.arg(account_id)::uuid)=7)
  and (kind <> 'preview' or author_id=sqlc.arg(account_id)::uuid)
  and (state in ('queued', 'running') or finished_at is null
       or finished_at >= sqlc.arg(retention_cutoff)::timestamptz)
order by created_at desc, id desc
limit sqlc.arg('limit');

-- name: DeleteReportRunsBefore :execrows
delete from runs where state not in ('queued', 'running') and finished_at < $1
  and not exists (
      select 1 from idempotency_keys
      where run_id = runs.id and created_at > statement_timestamp() - interval '24 hours'
  );

-- name: CountRunsByStateAndKind :many
select state, kind, count(*) as total from runs group by state, kind;

-- name: ListRunJournal :one
with visible as (
    select j.id, j.created_at
    from runs j
    where (sqlc.narg(run_id)::uuid is null or j.id = sqlc.narg(run_id)::uuid)
      and (j.state in ('queued', 'running') or j.finished_at is null
           or j.finished_at >= sqlc.arg(retention_cutoff)::timestamptz)
      and (sqlc.narg(dataset_id)::uuid is null or j.dataset_id = sqlc.narg(dataset_id)::uuid)
      and (coalesce(cardinality(sqlc.arg(report_ids)::uuid[]), 0) = 0 or j.report_id = any(sqlc.arg(report_ids)::uuid[]))
      and (coalesce(cardinality(sqlc.arg(actor_ids)::uuid[]), 0) = 0 or j.author_id = any(sqlc.arg(actor_ids)::uuid[]))
      and (sqlc.narg(kind)::text is null or j.kind = sqlc.narg(kind)::text)
      and (sqlc.narg(state)::text is null or j.state = sqlc.narg(state)::text)
      and (sqlc.narg(created_from)::timestamptz is null or j.created_at >= sqlc.narg(created_from)::timestamptz)
      and (sqlc.narg(created_to)::timestamptz is null or j.created_at < sqlc.narg(created_to)::timestamptz)
      and case when j.kind='dataset' then dataset_permission(j.dataset_id,sqlc.arg(account_id)::uuid) in ('view','edit','manage')
               else journal_run_visible(j.report_id,j.author_id,j.kind,sqlc.arg(account_id)::uuid,sqlc.arg(privileged)::boolean) end
), page as (
    select * from visible
    order by created_at desc, id desc
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
), projected as (
    select j.id, j.report_id, j.dataset_id, j.dataset_version, j.dataset_name,
           (j.report_id is not null and (report_permissions(j.report_id,sqlc.arg(account_id)::uuid) & 5)<>5) as restricted,
           case when j.kind = 'test' and (j.snapshot ? 'draft_dsl' or j.snapshot ? 'draft_title')
                then coalesce(nullif(j.snapshot ->> 'draft_title', ''), j.report_name)
                else coalesce(nullif(j.snapshot #>> '{dsl,title}', ''),
                              nullif(report_dsl_for_queries(r.dsl) ->> 'title', ''), j.report_name)
           end as report_title,
           j.kind, j.state, j.author_id, j.report_revision,
           case when j.author_id is not null then
               coalesce(nullif(a.display_name, ''), a.login, nullif(j.author_login, ''), 'Удалённая учётная запись')
           end as actor_name,
           case
               when j.kind = 'test' and (j.snapshot ? 'draft_dsl' or j.snapshot ? 'draft_title') then 'draft'
               when j.kind <> 'preview' and j.report_id is not null and jsonb_typeof(j.snapshot -> 'dsl') = 'object'
                    and nullif(j.snapshot ->> 'report_version', '0') is not null then 'version'
               else 'unknown'
           end as document_source,
           case when j.kind = 'preview' then nullif(j.snapshot ->> 'preview_node', '') end as preview_node,
           case when sqlc.narg(run_id)::uuid is not null and sqlc.arg(privileged)::boolean
                    and j.author_id = sqlc.arg(account_id)::uuid and j.kind = 'test'
                    and jsonb_typeof(j.snapshot -> 'draft_dsl') = 'string'
                    and j.snapshot -> 'file_only' = 'true'::jsonb and j.snapshot ->> 'telegram_chat_id' is null
                    and j.snapshot ->> 'report_id' is not distinct from j.report_id::text
                    and (j.report_id is null or (not r.archived and (report_permissions(j.report_id,sqlc.arg(account_id)::uuid) & 5)=5))
               then j.snapshot ->> 'draft_dsl'
           end as draft_dsl,
           nullif(j.snapshot ->> 'report_version', '0')::integer as report_version,
           j.created_at, j.started_at, j.finished_at, j.scheduled_at, j.deadline_at,
           j.error_code, j.skip_reason,
           case when j.kind = 'cleanup' then j.snapshot ->> 'cleanup_obligation_id' end as cleanup_obligation_id,
           -- Before L7.2, bot runs stored only a preset string.
           case when jsonb_typeof(j.snapshot -> 'period') = 'object'
               then j.snapshot -> 'period'
           end as period,
           files.artifacts, files.artifacts_expired, files.result_tables,
           case
               when sqlc.arg(privileged)::boolean and sqlc.narg(run_id)::uuid is not null
               then coalesce((
                   select jsonb_agg(to_jsonb(d) order by d.created_at, d.id)
                   from (
                       select id, state,
                              case when j.kind = 'web' and (j.snapshot ? 'recipient_version' or j.snapshot ? 'telegram_chat_id')
                                   then jsonb_build_object('channel', target->>'channel')
                                   else target end as target,
                              artifact_ids, created_at, updated_at,
                              case when error_code in ('delivery_failed', 'delivery_unknown')
                                  then error_code
                              end as error_code
                       from delivery_intents where run_id = j.id
                         and (j.report_id is null or (report_permissions(j.report_id,sqlc.arg(account_id)::uuid) & 5)=5)
                   ) d
               ), '[]'::jsonb)
           end as deliveries,
           case
               when j.kind = 'web' and j.snapshot ->> 'telegram_chat_id' is not null then 'telegram'
               when j.kind = 'web' and j.snapshot ? 'recipient_version' then 'email'
               when j.kind = 'web' then 'file'
               else j.kind
           end as mode
    from page
    join runs j on j.id = page.id
    left join reports r on r.id = j.report_id
    left join accounts a on a.id = j.author_id
    left join lateral (
        select jsonb_agg(to_jsonb(f) order by f.id) filter (
                   where f.format <> 'prism_table' and f.expires_at > statement_timestamp()
               ) as artifacts,
               jsonb_agg(jsonb_build_object('id', f.id, 'name', f.name, 'export_node', f.export_node)
                         order by f.export_node, f.name) filter (
                   where f.format = 'prism_table' and f.expires_at > statement_timestamp()
               ) as result_tables,
               bool_and(f.expires_at <= statement_timestamp()) as artifacts_expired
        from (
            select id, export_node, format, name, content_type, size_bytes, expires_at
            from artifacts
            where run_id = j.id and j.author_id = sqlc.arg(account_id)::uuid
              and j.kind <> 'view'
              and j.state not in ('queued', 'running', 'skipped')
              and case when j.kind = 'preview' then sqlc.arg(privileged)::boolean and j.state = 'succeeded'
                       when j.kind = 'test' and j.report_id is null then sqlc.arg(privileged)::boolean
                       else r.id is not null and not r.archived
                  end
        ) f
    ) files on true
)
select (select count(*) from visible)::bigint as total,
       coalesce(jsonb_agg(projected order by projected.created_at desc, projected.id desc), '[]'::jsonb)::jsonb as items
from projected;

-- name: ListRunJournalOptions :many
-- Та же видимость, что у ListRunJournal, до отбора и пагинации.
with visible as (
    select j.id, j.created_at, j.report_id, j.author_id
    from runs j
    where (j.state in ('queued', 'running') or j.finished_at is null
           or j.finished_at >= sqlc.arg(retention_cutoff)::timestamptz)
      and case when j.kind='dataset' then dataset_permission(j.dataset_id,sqlc.arg(account_id)::uuid) in ('view','edit','manage')
               else journal_run_visible(j.report_id,j.author_id,j.kind,sqlc.arg(account_id)::uuid,sqlc.arg(privileged)::boolean) end
), last_report as (
    select distinct on (report_id) report_id, id from visible
    where report_id is not null order by report_id, created_at desc, id desc
), last_actor as (
    select distinct on (author_id) author_id, id from visible
    where sqlc.arg(privileged)::boolean and author_id is not null order by author_id, created_at desc, id desc
)
select false::boolean as actor, v.report_id as id,
       coalesce(nullif(report_dsl_for_queries(r.dsl) ->> 'title', ''), r.name,
                nullif(j.snapshot #>> '{dsl,title}', ''), nullif(j.report_name, ''), 'Удалённый отчёт')::text as name
from last_report v
join runs j on j.id = v.id
left join reports r on r.id = v.report_id
union all
select true::boolean, v.author_id,
       coalesce(nullif(a.display_name, ''), a.login, nullif(j.author_login, ''), 'Удалённая учётная запись')::text
from last_actor v
join runs j on j.id = v.id
left join accounts a on a.id = v.author_id
order by name, id;
