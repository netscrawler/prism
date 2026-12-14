# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: S2.1–S2.4, EXP-1…EXP-3 в архиве. Ponytail full. Моки — `go tool mockery`.

## 1. Выход и условие

- [x] 1.1 Фазы исполнителя и evaluation над итоговым набором (D1). Тесты: ложное условие — выходы не исполняются, `skipped`; повтор одной таблицы схлопывается; одноимённые таблицы разных производителей дают `table_name_conflict`. Проверка: `go test ./internal/pipeline/...`.
- [x] 1.2 Исполнитель `snk.report` через `export.Render`, `node_id` в артефактах, ошибки выходов не отменяют остальные (D3, D5). Тест E09: блок метрики из двух строк — `render_failed` с путём, csv готов, итог `partial`. Проверка: `go test ./internal/pipeline/...`.
- [x] 1.3 Хеш итогового набора (D2), замена `Dataset.Hash` в dedup. Тесты S05: детерминирован при перестановке таблиц, меняется при смене типа колонки. Проверка: `go test ./internal/pipeline/... ./internal/orchestrator/...`.

## 2. Доставка

- [x] 2.1 Фильтр `html`, классы артефактов, альбомы по 10 в Telegram и Max (D3). Тесты: 12 png — два альбома; `html` не отправлен; `text` — сообщением. Проверка: `go test ./internal/delivery/...`.
- [x] 2.2 `nothing_to_deliver` в валидаторе DSL (D4). Тест: получатели + только `html` — ошибка. Проверка: `go test ./internal/dsl/...`.

## 3. Генератор

- [x] 3.1 Генератор и оркестратор на `pipeline.Run`, снятие заглушки `not_implemented_v2`. Интеграционный тест на имитаторе источника: отчёт v2 с `src.postgres` (pgxmock) → `xf.sql` → `snk.report` (csv) доставляется получателю-имитатору; E09: типы колонок из DuckDB, `lua_outputs_mismatch`. Проверка: `go test ./internal/generator/... ./internal/orchestrator/...`.

## 4. Интеграция

- [x] 4.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E09, S05, S07 закрыты.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(pipeline): выход snk.report и доставка артефактов`.
