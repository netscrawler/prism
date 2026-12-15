-- name: LockReportRecipient :one
select id, type, chat_id, email_id, remote_path from recipients where name = $1 for share;

-- name: LockReportChatChannel :one
select ch_type from chats where id = $1 for share;

-- name: LockReportEmailTemplate :one
select dest from email_templates where id = $1 for share;

-- name: LockReportCron :one
select id, cron from crons where name = $1 for share;

-- name: LockReportSecret :one
select name from secrets where name = $1 for share;

-- name: LockReportScript :one
select script from lua_scripts where name = $1 for share;
