# Spec Delta

## MODIFIED Requirements

### Requirement: Опции запроса
Свойство `options` узла `src.http` SHALL задавать `headers` (объект строк), `format`, `root`, `delimiter`, `sheet`, `auth` (`bearer`, `basic` или `header`), `auth_header`, `timeout`. Опции узла SHALL перекрывать значения из подключения; заголовки SHALL объединяться с перекрытием по имени. Неизвестный ключ или значение `format`/`auth` вне списка MUST отклоняться при проверке описания отчёта.

#### Scenario: Перекрытие заголовка
- **WHEN** в подключении `headers: {Accept: text/csv}`, в options узла `{"headers": {"Accept": "application/json"}}`
- **THEN** запрос уходит с `Accept: application/json`

#### Scenario: Неизвестная опция
- **WHEN** в ЛК сохраняют отчёт с узлом `src.http` и options `{"fromat": "csv"}`
- **THEN** проверка отчёта завершается ошибкой с путём к `fromat`, отчёт не сохраняется
