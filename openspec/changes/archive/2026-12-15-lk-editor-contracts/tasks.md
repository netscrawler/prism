# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: L4.1 в архиве. Ponytail full.

## 1. Контракты

- [x] 1.1 `httplib.ValidationError` (D2). Тесты: сортировка, 150 → 100 и `truncated`. Проверка: `go test ./internal/pkg/httplib/...`.
- [x] 1.2 OpenAPI `lk/schema/report`, `lk/dictionaries`, `lk/components`, затем обработчики (D1), права editor/admin. Тесты: viewer — 403; справочник подключений без DSN и URL; каталог содержит все 12 компонентов. Проверка: `go test ./internal/api/http/...` и контрактный тест.
- [x] 1.3 Тест согласованности через API (D3). Проверка: `go test ./internal/api/http/...`.

## 2. Интеграция

- [x] 2.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A08 закрыт; A35 — в части каталога и схемы, остаток — L6.1.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(lk): схема, справочники и каталог компонентов`.
