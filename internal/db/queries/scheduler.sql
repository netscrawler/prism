-- name: ListActiveCrons :many
select cron, name, event_type from crons where is_active = true;

-- name: GetSchedulerState :one
select singleton, desired_revision, applied_revision, state, error_code, updated_at
from scheduler_state
where singleton;

-- name: BumpSchedulerRevision :one
update scheduler_state
set desired_revision = desired_revision + 1,
    state = 'pending',
    error_code = null,
    updated_at = clock_timestamp()
where singleton
returning desired_revision, applied_revision, state;

-- name: NotifyScheduler :exec
notify scheduler;

-- name: MarkSchedulerApplied :execrows
update scheduler_state
set applied_revision = desired_revision,
    state = 'applied',
    error_code = null
where singleton and desired_revision = $1;

-- name: ClaimScheduledTick :many
with current_revision as (
    select 1
    from scheduler_state
    where singleton and desired_revision = sqlc.arg('revision')
    for share
), active_cron as (
    select c.id, c.event_type
    from crons c cross join current_revision
    where c.name = sqlc.arg('cron_name') and c.is_active and c.event_type = sqlc.arg('event_type')
), eligible as (
    select r.id as report_id, c.id as cron_id, c.event_type
    from active_cron c
    join report_crons rc on rc.cron_id = c.id
    join reports r on r.id = rc.report_id
    where r.active and not r.archived and not sqlc.arg('cleanup')::boolean

    union all

    select null::uuid, c.id, c.event_type
    from active_cron c
    where sqlc.arg('cleanup')::boolean
), claimed as (
    insert into cron_ticks (report_id, cron_id, scheduled_at, event_type)
    select report_id, cron_id, sqlc.arg('scheduled_at'), event_type
    from eligible
    on conflict do nothing
    returning report_id, cron_id, scheduled_at, event_type
)
select claimed.report_id, coalesce(r.name, sqlc.arg('cron_name'))::text as name,
       r.revision, claimed.cron_id, claimed.scheduled_at, claimed.event_type
from claimed
left join reports r on r.id = claimed.report_id
order by r.id;

-- name: MarkSchedulerError :exec
update scheduler_state
set state = 'error', error_code = $2
where singleton and desired_revision = $1;

-- name: LockScheduledCron :one
select id from crons
where name = sqlc.arg(cron_name) and is_active and event_type = sqlc.arg(event_type)
for share;

-- name: LockScheduledReports :many
select r.id
from reports r
join report_crons rc on rc.report_id = r.id
join crons c on c.id = rc.cron_id
where c.name = sqlc.arg(cron_name) and c.is_active and c.event_type = sqlc.arg(event_type)
  and r.active and not r.archived
order by r.id for share of r;
