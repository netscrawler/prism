# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E5.2, SYS-3 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение

- [x] 1.1 Миграция `NNN_live_results.sql` (D1) в `sqlc.yaml`, `task generate`; `live` в схеме DSL v2; пометка о ручном накате. Проверка: `go test ./internal/dsl/...`.

## 2. View

- [x] 2.1 Кеш, ключ набора и склейка (D1). Тесты E13: два зрителя в пределах TTL — один запуск; одновременные — склейка; после TTL — новый запуск, прежний результат с пометкой; смена revision — новый ключ. Проверка: `go test ./internal/runqueue/...`.
- [x] 2.2 Исполнение `view` (D3): предки всех выходов, html одного узла, без доставки, dedup и версий; `evaluation=false` — «нет данных». Проверка: `go test ./internal/pipeline/...`.
- [x] 2.3 Лимиты (D2): один `view` на учётку с отменой предыдущего, половина слотов, 429 с `Retry-After`, очистка (D4). Тесты E14: второй запрос отменяет первый; cron получает слот при очереди `view`. Проверка: `go test ./internal/runqueue/...`.

## 3. Маршрут

- [x] 3.1 OpenAPI и обработчики по D5: POST с JSON 200/202, GET результата с `WriteDashboard`, доступ по отчёту (viewer тоже), `live_disabled`, проверка параметров. Тесты E13 и E14: без доступа — 404; без `live.enabled` — 409; чужой ID запуска скрыт. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 4. Интеграция

- [x] 4.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E13, E14 закрыты.
- [x] 4.2 `/security-review` (живые запросы зрителей), замечания устранены.

Локальное ревью проверило CSRF для POST, повторную проверку доступа и ревизии для GET, CSP, изоляцию HTML от обычной выдачи артефактов и квоту очереди. Исправлена видимость собственного `view` в журнале viewer. Это проверяет `TestPostgresLKLiveDashboard`.

Итоговый прогон на PostgreSQL 9.6.24 завершился успешно. `go test -parallel=2 ./...`, Chromium и обновление схемы с 023 на 024 прошли, линтер сообщил `0 issues`.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): живой дашборд`.
- На существующей БД вручную применить `migrations/init.sql/024_live_results.sql` перед запуском новой версии.
