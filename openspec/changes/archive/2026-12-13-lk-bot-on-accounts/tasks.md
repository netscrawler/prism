# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: ЛК-1, ЛК-2, L3.1 в архиве. Ponytail full. Сгенерированный код не править: моки — `go tool mockery`.

## 1. Принципал бота

- [x] 1.1 `auth.TelegramPrincipal` и фильтры `ViewerFilter`, `EditorFilter`, `DeliveryFilter` (D1, D2), перевод роутера бота. Тесты: непривязанный ID — отказ; отключённая учётка, `ad_denied`, ldap старше 24 часов — отказ; viewer не видит журнал; editor без `manage_delivery` не видит кроны; колбэк после понижения роли — отказ. Проверка: `go test ./internal/auth/... ./internal/tg_bot/...`.

## 2. Удаление пользователей бота

- [x] 2.1 Удалить управление пользователями из бота, `service/user.go`, `store/user_store.go`, `user.sql`, роли бота (D3); заглушка для старых колбэков; миграция `NNN_drop_bot_users.sql` в `sqlc.yaml`, `task generate`, моки; пометка о ручном накате. Тест: колбэк `manage_users` — ответ-заглушка. Проверка: `go build ./... && go test ./internal/tg_bot/... ./internal/store/...`.

## 3. Уведомления

- [x] 3.1 Адресаты административных уведомлений и алертов (D4), метрика недоставленных в `docs/metrics.md`. Тесты: без `alerts.chat_id` получают admin с Telegram; отключённый и ldap с устаревшими правами — нет; пустой список — warn и счётчик. Проверка: `go test ./internal/tg_bot/... ./internal/runlog/...`.

## 4. Интеграция

- [x] 4.1 Обновить README (бот и учётки, привязка через ЛК). Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A07 и A33 закрыты.
- [x] 4.2 `/security-review` (права в боте), замечания устранены. Ревью завершено локально по диффу. Старые кнопки чатов отклоняются, новые используют ID записи.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(tg): бот работает по учёткам ЛК`.
- На существующей БД разработки вручную применить миграцию `migrations/init.sql/020_drop_bot_users.sql` перед запуском новой версии.
