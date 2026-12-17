# Spec Delta

## MODIFIED Requirements

### Requirement: Флаг дедупликации
У отчёта SHALL быть флаг `dedup` (по умолчанию false), который задаётся в DSL и читается редактором в составе DSL. Если флаг выключен, поведение отчёта MUST NOT меняться.

#### Scenario: Старый JSON без флага
- **WHEN** в ЛК сохраняется DSL отчёта без поля `dedup`
- **THEN** отчёт сохраняется с `dedup = false` и после включения отправляется на каждом срабатывании, как раньше

#### Scenario: Экспорт
- **WHEN** редактор получает JSON отчёта через API ЛК с `dedup = true`
- **THEN** в JSON отчёта есть `"dedup": true`
