# Spec Delta

## MODIFIED Requirements

### Requirement: Вызов из Lua
Lua-скрипты SHALL вызывать коллектор как `collector.grafana_alerts.collect(name, mode, params)`, где `name` — имя подключения вида `grafana`, с той же логикой, что у запроса `grafana_alerts`. Функция SHALL быть доступна только при наличии хотя бы одного подключения вида `grafana` и возвращать `rows, nil` или `nil, err`.

#### Scenario: Нет секции grafana
- **WHEN** нет ни одного подключения вида `grafana`
- **THEN** в Lua `collector.grafana_alerts` равен nil
