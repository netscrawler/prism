-- name: ApplyTelegramTopic :execrows
-- Согласуем закрытие даже ранее неизвестной темы с чтением чата для снимка.
insert into telegram_topics (chat_id, thread_id, name, closed, name_order, state_order)
select c.id, sqlc.arg(thread_id)::integer, sqlc.arg(name)::text, sqlc.arg(closed)::boolean,
       sqlc.arg(name_order)::bigint[], sqlc.arg(state_order)::bigint[]
from chats c where c.chat_id = sqlc.arg(chat_id) and c.ch_type = 'tg' for no key update
on conflict (chat_id, thread_id) do update set
    name = case when excluded.name_order > telegram_topics.name_order then excluded.name else telegram_topics.name end,
    closed = case when excluded.state_order > telegram_topics.state_order then excluded.closed else telegram_topics.closed end,
    name_order = greatest(telegram_topics.name_order, excluded.name_order),
    state_order = greatest(telegram_topics.state_order, excluded.state_order);

-- name: ListTelegramTopics :many
select t.thread_id, t.name, t.closed
from telegram_topics t join chats c on c.id = t.chat_id
where c.public_id = sqlc.arg(public_id) and c.ch_type = 'tg' and t.name <> ''
  and delivery_permissions(c.public_id,sqlc.arg(actor)::uuid) & 1 <> 0
order by t.name, t.thread_id;

-- name: LockOpenTelegramTopic :one
select thread_id from telegram_topics
where chat_id = $1 and thread_id = $2 and name <> '' and not closed for share;

-- name: GetTelegramTopicRequest :one
select chat_public_id, name, thread_id, rejected from telegram_topic_requests
where actor_id = $1 and request_key = $2;

-- name: ReserveTelegramTopic :execrows
insert into telegram_topic_requests (actor_id, request_key, chat_public_id, name)
select sqlc.arg(actor_id)::uuid, sqlc.arg(request_key)::text, c.public_id, sqlc.arg(name)::text
from chats c where c.public_id = sqlc.arg(public_id) and c.ch_type = 'tg' and c.membership = 'member'
on conflict do nothing;

-- name: RejectTelegramTopic :exec
update telegram_topic_requests set rejected = true
where actor_id = $1 and request_key = $2 and thread_id is null;

-- name: FinishTelegramTopic :one
with finished as (
    update telegram_topic_requests set thread_id = sqlc.arg(thread_id)::integer
    where actor_id = sqlc.arg(actor_id) and request_key = sqlc.arg(request_key)
          and chat_public_id = sqlc.arg(chat_public_id) and thread_id is null and not rejected
    returning chat_public_id, name
)
insert into telegram_topics (chat_id, thread_id, name)
select c.id, sqlc.arg(thread_id)::integer, f.name
from chats c join finished f on c.public_id = f.chat_public_id
on conflict (chat_id, thread_id) do update set
    name = case when telegram_topics.name = '' then excluded.name else telegram_topics.name end
returning thread_id;
