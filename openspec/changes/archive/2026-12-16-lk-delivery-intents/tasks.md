# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: L7.1–L7.4 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение и классификация

- [x] 1.1 Миграция `NNN_delivery_intents.sql` (D1) в `sqlc.yaml`, `task generate`; пометка о ручном накате. Проверка: `go build ./...`.
- [x] 1.2 `delivery.Outcome` в доставщиках и `retry` только для `NotSent` (D2). Тесты на `httptest` и фейковом SMTP: обрыв до отправки — повтор; таймаут после передачи тела — `Unknown` без повтора; 429 с `retry_after` — повтор. Проверка: `go test ./internal/delivery/... ./internal/pkg/retry/...`.

## 2. Доставка через намерения

- [x] 2.1 Оркестратор: намерение → проверка прав → вызов → результат (D1), независимость получателей. Тесты A16: несколько экспортов одного формата — разные `artifact_id`; один из трёх получателей упал — `partial`; file/test не рассылают получателям. Проверка: `go test ./internal/orchestrator/...`.
- [x] 2.2 Потеря БД и блокировки, восстановление при старте (D3). Тесты A30: потеря БД между намерением и подтверждением — нет повторной рассылки, `interrupted`; отзыв доступа блокирует не начатые отправки. Проверка: `go test ./internal/orchestrator/... ./internal/runqueue/...`.
- [x] 2.3 Итог по режимам (D4). Тесты A29 и A19: файлы без доставок — `failed`; часть — `partial`; `unknown` — `interrupted`; evaluation false — нет файлов; версия дашборда + все доставки упали — `partial`; partial/unknown не повторяются. Проверка: `go test ./internal/orchestrator/...`.

## 3. Интеграция

- [x] 3.1 Статусы доставки в полном журнале (`GET lk/runs/{id}`) и OpenAPI; метрики `delivery_failed`/`unknown` в `docs/metrics.md`. Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A16, A19, A29, A30 закрыты.

Проверка с PostgreSQL 9.6.24: сборка и `go test -parallel 2 ./...` завершились с кодом 0. `go tool golangci-lint run --fix=false` вывел `0 issues.`.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(delivery): намерения доставки и честные итоги`.
- На БД разработки применить `migrations/init.sql/020_delivery_intents.sql` вручную.
