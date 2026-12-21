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
where report_id = (select id from reports where name = sqlc.arg(report_name))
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
    left join reports r on r.id = j.report_id
    where (sqlc.narg(run_id)::uuid is null or j.id = sqlc.narg(run_id)::uuid)
      and (j.state in ('queued', 'running') or j.finished_at is null
           or j.finished_at >= sqlc.arg(retention_cutoff)::timestamptz)
      and (coalesce(cardinality(sqlc.arg(report_ids)::uuid[]), 0) = 0 or j.report_id = any(sqlc.arg(report_ids)::uuid[]))
      and (coalesce(cardinality(sqlc.arg(actor_ids)::uuid[]), 0) = 0 or j.author_id = any(sqlc.arg(actor_ids)::uuid[]))
      and (sqlc.narg(kind)::text is null or j.kind = sqlc.narg(kind)::text)
      and (sqlc.narg(state)::text is null or j.state = sqlc.narg(state)::text)
      and (sqlc.narg(created_from)::timestamptz is null or j.created_at >= sqlc.narg(created_from)::timestamptz)
      and (sqlc.narg(created_to)::timestamptz is null or j.created_at < sqlc.narg(created_to)::timestamptz)
      and case when sqlc.arg(privileged)::boolean then j.kind <> 'preview' or j.author_id = sqlc.arg(account_id)::uuid
               else j.author_id = sqlc.arg(account_id)::uuid and j.kind in ('web', 'telegram', 'view')
                   and report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg(account_id)::uuid)
          end
), page as (
    select * from visible
    order by created_at desc, id desc
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
), projected as (
    select j.id, j.report_id,
           coalesce(nullif(report_dsl_for_queries((j.snapshot ->> 'draft_dsl')::json) ->> 'title', ''),
                    nullif(j.snapshot #>> '{dsl,title}', ''),
                    nullif(report_dsl_for_queries(r.dsl) ->> 'title', ''), j.report_name) as report_title,
           j.kind, j.state, j.author_id, j.report_revision,
           nullif(j.snapshot ->> 'report_version', '0')::integer as report_version,
           j.created_at, j.started_at, j.finished_at, j.scheduled_at, j.deadline_at,
           j.error_code, j.skip_reason,
           case when j.kind = 'cleanup' then j.snapshot ->> 'cleanup_obligation_id' end as cleanup_obligation_id,
           -- Before L7.2, bot runs stored only a preset string.
           case when jsonb_typeof(j.snapshot -> 'period') = 'object'
               then j.snapshot -> 'period'
           end as period,
           case
               when j.author_id = sqlc.arg(account_id)::uuid
                   and j.kind <> 'view'
                   and j.state not in ('queued', 'running', 'skipped')
                   and case when j.kind = 'preview' then sqlc.arg(privileged)::boolean and j.state = 'succeeded'
                            when j.kind = 'test' and j.report_id is null then sqlc.arg(privileged)::boolean
                            else r.id is not null and not r.archived and (sqlc.arg(privileged)::boolean or
                                 (j.kind in ('web', 'telegram') and report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg(account_id)::uuid)))
                       end
               then (
                   select jsonb_agg(to_jsonb(a) order by a.id)
                   from (
                       select id, export_node, format, name, content_type, size_bytes, expires_at
                       from artifacts
                       where run_id = j.id and expires_at > statement_timestamp()
                   ) a
               )
           end as artifacts,
           case
               when sqlc.arg(privileged)::boolean and sqlc.narg(run_id)::uuid is not null
               then coalesce((
                   select jsonb_agg(to_jsonb(d) order by d.created_at, d.id)
                   from (
                       select id, state, target, artifact_ids, created_at, updated_at,
                              case when error_code in ('delivery_failed', 'delivery_unknown')
                                  then error_code
                              end as error_code
                       from delivery_intents where run_id = j.id
                   ) d
               ), '[]'::jsonb)
           end as deliveries,
           case
               when j.kind = 'web' and j.snapshot ->> 'telegram_chat_id' is not null then 'telegram'
               when j.kind = 'web' then 'file'
               else j.kind
           end as mode
    from page
    join runs j on j.id = page.id
    left join reports r on r.id = j.report_id
)
select (select count(*) from visible)::bigint as total,
       coalesce(jsonb_agg(projected order by projected.created_at desc, projected.id desc), '[]'::jsonb)::jsonb as items
from projected;

-- name: ListRunJournalOptions :many
-- Та же видимость, что у ListRunJournal, до отбора и пагинации.
with visible as (
    select j.id, j.created_at, j.report_id, j.author_id
    from runs j
    left join reports r on r.id = j.report_id
    where (j.state in ('queued', 'running') or j.finished_at is null
           or j.finished_at >= sqlc.arg(retention_cutoff)::timestamptz)
      and case when sqlc.arg(privileged)::boolean then j.kind <> 'preview' or j.author_id = sqlc.arg(account_id)::uuid
               else j.author_id = sqlc.arg(account_id)::uuid and j.kind in ('web', 'telegram', 'view')
                   and report_visible_to(r.id, r.active, r.archived, r.all_access, sqlc.arg(account_id)::uuid)
          end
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
