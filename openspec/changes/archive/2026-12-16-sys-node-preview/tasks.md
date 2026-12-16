# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: ЛК-7 в архиве. Ponytail full.

## 1. Исполнение

- [x] 1.1 Целевой узел в исполнителе и `PreviewResult` (D1). Тесты S11 и E10: исполняются только предки; 100 строк; `snk.report` даёт только html; доставок и dedup нет. Проверка: `go test ./internal/pipeline/...`.

## 2. Запуск

- [x] 2.1 Тип `preview` в очереди: снимок из тела, срок 1 час, видимость только автору, ограничение «учётка + preview» (D2, D3). Тесты: чужой — 404 и нет в списке; через час — 410; в снимке и результате нет DSN и токенов (S02). Проверка: `go test ./internal/runqueue/...`.
- [x] 2.2 OpenAPI `POST lk/runs/preview`, затем обработчик с проверкой DSL, параметров (все ошибки сразу), `Idempotency-Key`, аудитом. Тесты A36: неверные `params` — 422; viewer — 403; повтор ключа — тот же запуск. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S11, E10, A36, S02 закрыты.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(pipeline): предпросмотр узла`.

## Проверка

- `CGO_ENABLED=1 go build ./...` — код 0.
- `go test ./...` с PostgreSQL 9.6 — код 0.
- `go tool golangci-lint run --fix=false` — `0 issues`.
