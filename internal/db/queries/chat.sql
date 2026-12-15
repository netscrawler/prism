-- chat.sql
-- CRUD-запросы для таблицы chats, используемые ChatStore и
-- ReportStore.Create (FindChatIDByChatID/CreateChat, добавлены в фазе 1).

-- name: FindChatIDByChatID :one
select id from chats where chat_id = $1 and ch_type = 'tg';

-- name: FindChatIDByChannel :one
select id from chats where chat_id = $1 and ch_type = $2;

-- name: CreateChat :one
insert into chats(chat_id, title, type, description, is_active, ch_type, public_id)
values ($1, $2, $3, $4, $5, $6, $7)
returning id;

-- name: GetChatByID :one
select id, chat_id, title, type, description, is_active, ch_type
from chats
where id = $1 and ch_type = 'tg';

-- name: ListChats :many
select id, chat_id, title, type, description, is_active, ch_type
from chats
where is_active = false and ch_type = 'tg';

-- name: DeleteChat :execrows
delete from chats where id = $1 and ch_type = 'tg';

-- name: LockTelegramChatForDelete :one
select id from chats where id = $1 and ch_type = 'tg' for update;
