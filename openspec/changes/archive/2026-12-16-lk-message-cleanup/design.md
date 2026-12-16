# Design

## Context

- `internal/orchestrator/deleter.go` удаляет сообщения из `sent_messages` по событию крона очистки; повтор удаления — по `delivery-retry`. Намерения доставки и журнал `runs` — L7.1, L7.5.
- L7.1–L7.7 в архиве. Фиксация исхода отправки в L7.5 проходит через `internal/delivery/intent`; текущая запись в `sent_messages` выполняется позже, после доставки.

## Decisions

### D1. Обязательства
`delete_obligations(id, channel, chat_id, thread_id, message_id, due_at, state pending|done|failed, attempts, last_attempt_at, first_failed_at, source_run_id)` без внешних ключей на отчёт и получателя. Создаётся в той же транзакции, что фиксация `sent` намерения (L7.5).

Решение пользователя от 2026-12-16. При обновлении реестр `delete_obligations` начинается пустым. Ранее отправленные сообщения остаются в чатах. Миграция убирает старую таблицу `sent_messages` после переключения всех потребителей на новый реестр.

### D2. Исполнение
Проход: по тику крона очистки и при старте — выборка `pending` с `due_at <= now()` и (`last_attempt_at is null or last_attempt_at < now() - 1h`), для каждой — запуск `cleanup` в журнале, удаление, итог. «Нет сообщения» (Telegram 400 message to delete not found, аналог Max) — `done`. `first_failed_at` старше 7 суток — `failed` и административное уведомление (L3.2, вне правил S4.1).

## Risks / Trade-offs

- [Крон очистки отключён навсегда] → просроченные обязательства всё равно догоняются при старте и по периодической задаче раз в час.
