# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E1.1 в архиве. Ponytail full.

## 1. Выражения

- [x] 1.1 `internal/export/expr`: окружения `RuleEnv`, `SubstEnv`, `URLEnv` и разбор `${…}` (D2); перенос `RowEngine` из `exportV2:internal/evaluator/rows.go`. Тесты: вложенные скобки и строки с `}` внутри подстановки; неизвестная переменная — ошибка; `tables["Продажи"]` компилируется. Проверка: `go test ./internal/export/expr/...`.

## 2. Проверка

- [x] 2.1 `layout.Validate` (D1, D3): дубли `id`, ссылки на таблицы, компиляция всех CEL, формат без блоков. Тесты на сценарии спеки и на наборе `testdata/{valid,invalid}`. Проверка: `go test ./internal/export/layout/...`.
- [x] 2.2 Тест согласованности: каждый пример набора проверяется схемой и `Validate`, вердикты по структуре совпадают. Проверка: `go test ./internal/export/layout/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E01 закрыт.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): проверка layout`.
