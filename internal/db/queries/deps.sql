-- name: ListRecipientsUsingChat :many
select id, public_id, name, type
from recipients
where chat_id = $1
order by id;

-- name: ListReportsUsingChat :many
select distinct r.id, r.name, r.archived
from reports r
join report_recipients rr on rr.report_id = r.id
join recipients rc on rc.id = rr.recipient_id
where rc.chat_id = $1
order by r.name;

-- name: ListReportsUsingRecipient :many
select r.id, r.name, r.archived
from reports r
join report_recipients rr on rr.report_id = r.id
where rr.recipient_id = $1
order by r.name;

-- name: ListAlertRulesUsingRecipient :many
select id
from alert_rules
where recipient_id = $1
order by id;

-- name: ListReportsUsingCron :many
select r.id, r.name, r.archived
from reports r
join report_crons rc on rc.report_id = r.id
where rc.cron_id = $1
order by r.name;
