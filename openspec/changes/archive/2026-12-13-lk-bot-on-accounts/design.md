# Design

## Context

- `middlewares.Mw` с `AdminFilter`/`UserFilter` по `UserProvider.IsAllowed(tgID) → role` (`primary|admin|user|denied`). `handlers/admin.go` содержит управление пользователями (`manage_users`, `add_user`, `delete_user`, `show_user`). `service/notify.go` `SendAdminNotify` рассылает по `GetAllAdmins`; `runlog/alerter.go` — алерты запусков.
- Матрица прав `auth` (L1.6), полномочия (L2.1), признаки `ad_denied`/`ad_checked_at` (L2.3), `accounts.telegram_id` (L3.1).
- Предпосылки: архивированы ЛК-1, ЛК-2, L3.1. Перед apply сверить с кодом (`/opsx:update`).

## Goals / Non-Goals

**Goals:** бот по учёткам и матрице, удаление пользователей бота, адресаты алертов.

**Non-Goals:** запуск отчётов из бота через очередь (L7.2), видимость отчётов viewer по группам (L4.1 даёт правило; до L4.1 viewer в боте видит только отчёты «для всех» по существующему признаку).

## Decisions

### D1. Принципал бота
`UserProvider` заменяется на `auth.TelegramPrincipal(ctx, tgID) (Principal, error)`: учётка по `telegram_id`, тот же расчёт состояния, что в HTTP-middleware (disabled, ad_denied, 24 часа, роль, полномочия). Фильтры роутера: `ViewerFilter` (любая включённая учётка), `EditorFilter` (editor|admin), `DeliveryFilter` (admin или editor с `manage_delivery`). `audit.Actor` со способом `bot`.

### D2. Проверка на каждом действии
Фильтры telego выполняются на каждом апдейте, включая колбэки, поэтому повторная проверка — это просто вызов принципала без кэша. Меню и отчёты доступны в личном чате отправителя. Команда `/add` по-прежнему доступна в группе с правом управления доставкой. Для действий с изменением состояния (крон, чат) проверка повторяется в сервисе перед записью (L5.x подключит ревизии).

### D3. Удаление пользователей бота
Удаляются: колбэки управления пользователями, `service/user.go` (кроме проверки принципала), `store/user_store.go`, запросы `user.sql`, `models.User` с ролями. Миграция `DROP TABLE users`. Старые колбэки `manage_users` и т. п. получают ответ-заглушку.

### D4. Адресаты уведомлений
`Notify.SendAdminNotify` получает получателей запросом «учётки admin, telegram_id not null, not disabled, not ad_denied, (source=local or ad_checked_at >= now()-24h)». При пустом списке — предупреждение о недоставке и счётчик `admin_notify_undelivered_total`. Исходный текст используется только для отправки в Telegram.

## Risks / Trade-offs

- [После выкатки бот не отвечает никому, пока учётки не привязали Telegram] → это и есть требование; инструкция выпуска (L9.3) описывает порядок: создать admin, привязать Telegram.
