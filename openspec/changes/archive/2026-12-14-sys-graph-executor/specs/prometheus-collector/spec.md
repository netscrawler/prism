# Spec Delta

## MODIFIED Requirements

### Requirement: Запрос типа prom
Узел `src.prometheus` SHALL выполнять PromQL из свойства `query` в источнике подключения из поля `connection` узла. Результат SHALL становиться типизированной таблицей узла с именем `output`.

#### Scenario: Успешный сбор
- **WHEN** узел `src.prometheus` с `connection: "main"`, `query: "up"`
- **THEN** таблица узла содержит по строке на каждую серию ответа

#### Scenario: Неизвестный источник
- **WHEN** подключение из `connection` недоступно при исполнении
- **THEN** узел завершается ошибкой `source_failed` с именем подключения и запуск останавливается
