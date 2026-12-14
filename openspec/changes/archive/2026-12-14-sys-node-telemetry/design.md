# Design

## Context

- Журнал запусков — `report_runs` и `internal/runlog` (запись статуса, ошибки, срок хранения). Исполнитель графа — S2.3–S2.5.
- Предпосылки: архивированы S2.1–S2.5. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Хранение
`run_node_telemetry(run_id, node_id, component, state, started_at, duration_ms, tables jsonb [{name, rows}], artifacts jsonb [{name, size}], code, message)`, PK `(run_id, node_id)`, каскадное удаление с записью журнала — срок хранения тот же. Альтернатива — jsonb-колонка в `report_runs` — отвергнута: дорого обновлять по узлам и фильтровать.

### D2. Сбор
Исполнитель ведёт `map[nodeID]*NodeTelemetry` и заполняет на старте и завершении узла; после остановки запуска неисполненные нужные узлы получают `cancelled`, ненужные — `pruned`. Запись — одной пакетной вставкой при фиксации итога запуска.

### D3. Метрики и логи
`sbot_node_duration_seconds{component}` и `sbot_node_errors_total{component,code}`; логгер узла — `log.With("run_id", …, "node_id", …)`. Описание метрик — `docs/metrics.md`.

### D4. Доступ
До L7.3 телеметрия выводится в существующем просмотре журнала бота только editor/admin (фильтры бота L3.2). Маршруты API — L7.3.
