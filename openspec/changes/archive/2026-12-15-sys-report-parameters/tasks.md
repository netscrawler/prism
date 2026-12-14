# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: SYS-2 в архиве. Ponytail full.

## 1. Объявления и проверка

- [x] 1.1 `internal/params`: `Validate`, `Resolve`, `RequiresRequest` (D1, D4). Табличные тесты: все шесть кодов; три ошибки сразу; неизвестное имя отклоняется. Проверка: `go test ./internal/params/...`.
- [x] 1.2 Схема `parameters` в DSL v2 и проверки объявлений (типы, `enum`, `pattern`, `default`, `options_from` против `enum`, зарезервированные имена). Тесты по сценариям спеки; общий набор примеров DSL дополнен. Проверка: `go test ./internal/dsl/...`.

## 2. Доступ к значениям

- [x] 2.1 `_params` в `duck.Session` с периодом (D2). Тесты: фильтр по `_params`; значение с кавычками не меняет SQL; период за `yesterday`. Проверка: `go test ./internal/processor/duck/... ./internal/pipeline/...`.
- [x] 2.2 `params` в CEL (`EvalStr`, `Evaluate`) и в Lua (только чтение) (D3). Тесты: `=params.region`; запись в `params` из Lua — ошибка. Проверка: `go test ./internal/evaluator/... ./internal/processor/lua/...`.

## 3. Пути запуска

- [x] 3.1 Cron и бот — значения по умолчанию, снимок с источником значений; бот отвечает для обязательных без default; `ctl apply` отклоняет связь с кроном (D4). Тесты по сценариям спеки. Проверка: `go test ./internal/orchestrator/... ./internal/tg_bot/... ./internal/cli/...`.

## 4. Интеграция

- [x] 4.1 README: параметры, `_params`, период в SQL. Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S09 — кроме публичной ссылки (L7.7); A36 — кроме API (S5.1).
- [x] 4.2 `/security-review` (Lua-песочница, параметры в SQL), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(report): параметры отчёта`.
