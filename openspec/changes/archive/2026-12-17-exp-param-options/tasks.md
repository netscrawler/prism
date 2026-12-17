# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E6.1 в архиве. Ponytail full.

## 1. Варианты

- [x] 1.1 Проверка `options_from.table` при сохранении, исполнение `view` с целью `options` и выборка значений (D1, D2). Тесты E15: только предки узла; 5000 значений → 1000 по возрастанию; кеш в пределах TTL. Проверка: `go test ./internal/dsl/... ./internal/pipeline/... ./internal/runqueue/...`.
- [x] 1.2 OpenAPI `GET params/{name}/options`, затем обработчик (D3): обязательная CSRF-проверка для сессий, доступ по отчёту, 404 без `options_from`, 200 или 202. Тесты: сессия без CSRF получает 403, неверное значение фильтра в живом запросе — 422 `param_type`. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 2. Интеграция

- [x] 2.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E15 — в части `options_from`; остаток — E6.3.

Итоговый прогон на PostgreSQL 9.6.24 прошёл. Сборка и `go test -parallel=2 ./...` завершились успешно, линтер сообщил `0 issues`.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): варианты параметров для фильтров`.
