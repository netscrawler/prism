# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: ЛК-1, ЛК-2 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение

- [x] 1.1 Миграция `NNN_telegram_link.sql` (D1) в `sqlc.yaml`, запросы, `task generate`; пометка о ручном накате. Проверка: `go build ./...`.

## 2. Коды и привязка

- [x] 2.1 Выдача кода по сессии с лимитом 5/час, аннулирование прежнего; OpenAPI и обработчик `POST auth/telegram-link`; аудит. Тесты: второй код аннулирует первый; 6-я выдача — 429; по токену — 403. Проверка: `go test ./internal/auth/... ./internal/api/http/...`.
- [x] 2.2 Применение кода (D2) и `/link` в боте только в личном чате, лимит попыток (D3). Тесты: истёкший/неизвестный/повторный — одно сообщение; гонка двух `/link` — одна привязка; занятый ID — `telegram_already_linked`; групповой чат — отказ. Проверка: `go test ./internal/auth/... ./internal/tg_bot/...`.
- [x] 2.3 Отвязка: OpenAPI и обработчики `DELETE auth/telegram-link` и `DELETE lk/users/{id}/telegram-link`, аннулирование кодов, аудит; реализация отзыва кодов в `Revoker` и в смене пароля. Тесты: после отвязки код не применяется; смена пароля аннулирует код. Проверка: `go test ./internal/auth/... ./internal/api/http/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A07 в части кода и привязки; остаток — L3.2.
- [x] 3.2 `/security-review`, замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(tg): привязка Telegram к учётке ЛК`.
- На существующую БД разработки вручную накатить `migrations/init.sql/019_telegram_link.sql`.
