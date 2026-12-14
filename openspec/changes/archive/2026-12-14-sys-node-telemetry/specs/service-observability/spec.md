# Spec Delta

## ADDED Requirements

### Requirement: Метрики узлов графа
`/metrics` SHALL отдавать гистограмму длительности исполнения узлов и счётчик ошибок узлов с метками `component` и кодом ошибки. Метки с именем отчёта или `node_id` MUST NOT использоваться.

#### Scenario: Ошибка SQL-узла
- **WHEN** узел `xf.sql` завершился `sql_failed`
- **THEN** счётчик ошибок узлов с `component="xf.sql"` и `code="sql_failed"` увеличился на 1, без метки отчёта
