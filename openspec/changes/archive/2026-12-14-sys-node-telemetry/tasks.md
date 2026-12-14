# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: S2.1–S2.5 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение

- [x] 1.1 Миграция `NNN_run_node_telemetry.sql` (D1) в наборе v2 и `sqlc.yaml`, запросы, `task generate`; пометка о ручном накате. Проверка: `go build ./...`.

## 2. Сбор и метрики

- [x] 2.1 Сбор телеметрии в исполнителе и запись при фиксации итога (D2). Тесты: состояния `succeeded/failed/warned/pruned/cancelled`; строки по таблицам; размеры артефактов; данных отчёта в записи нет. Проверка: `go test ./internal/pipeline/... ./internal/runlog/...`.
- [x] 2.2 Метрики узлов и логгер узла (D3), `docs/metrics.md`. Тесты: метки только `component`, `code`; лог содержит `run_id` и `node_id`. Проверка: `go test ./internal/metrics/... ./internal/pipeline/...`.
- [x] 2.3 Вывод телеметрии в журнале бота только editor/admin (D4). Тест: viewer не видит. Проверка: `go test ./internal/tg_bot/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S08 — кроме `dependency_changed` (L7.2).

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(runlog): телеметрия узлов запуска`.
- На БД разработки накатить миграцию вручную.
