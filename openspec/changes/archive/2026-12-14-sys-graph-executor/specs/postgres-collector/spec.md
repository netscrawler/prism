# Spec Delta

## MODIFIED Requirements

### Requirement: Запрос типа pg
Узел `src.postgres` SHALL выполнять SQL из свойства `query` в базе подключения из поля `connection` узла. Результат SHALL становиться типизированной таблицей узла с именем `output` и порядком колонок запроса.

#### Scenario: Успешный сбор
- **WHEN** узел `src.postgres` с `connection: "analytics"`, `query: "select 1 as x"`
- **THEN** таблица узла содержит колонку `x` типа `integer` и строку `[1]`

#### Scenario: Неизвестная база
- **WHEN** подключения из `connection` нет
- **THEN** описание не проходит проверку, а если подключение удалено после принятия запуска — узел завершается ошибкой `source_failed` с именем подключения и запуск останавливается
