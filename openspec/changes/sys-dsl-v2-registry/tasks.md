# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: S1.1 и EXP-1…EXP-3 в архиве. Ponytail full.

## 1. Реестр компонентов

- [ ] 1.1 `internal/component`: `Def`, регистрация 12 компонентов со схемами свойств, правилами входов и подключений (D2). Тесты: имена по шаблону; `connection_kind_mismatch`; синглтон без `connection` → `default`; `script` и `script_name` вместе — ошибка. Проверка: `go test ./internal/component/...`.

## 2. DSL v2

- [ ] 2.1 `internal/dsl`: модель и строгий разбор (D1), `uses_period` по умолчанию `true`, `x-ui` до 256 KiB. Тесты: v1 и `schema_version: 1` отклоняются; повторяющийся ключ — ошибка; `x-ui` возвращается байт в байт. Проверка: `go test ./internal/dsl/...`.
- [ ] 2.2 Валидатор графа и компонентов (D3). Тесты по сценариям S04: цикл, вход у источника, выход как вход, неизвестный компонент и свойство, `connection_kind_mismatch`, конфликт имён, `_params`, отчёт без `snk.report`; layout с таблицей не из входов (S12). Проверка: `go test ./internal/dsl/...`.
- [ ] 2.3 JSON Schema отчёта из реестра и общий набор примеров (D4). Тест: схема и валидатор совпадают на наборе. Проверка: `go test ./internal/dsl/...`.

## 3. Интеграция

- [ ] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S04 и S12 закрыты.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(dsl): описание отчёта v2 и реестр компонентов`.
