# Spec Delta

## MODIFIED Requirements

### Requirement: Переменные периода в параметрах
В выражениях параметров источников (значения `params`, которые начинаются с `=`) SHALL быть доступны переменные `period_from` и `period_to` типа timestamp: начало периода включительно и конец не включительно. У отчёта с `uses_period: true` те же значения SHALL быть доступны в SQL как столбцы `period_from` и `period_to` таблицы `_params` и в Lua как `params.period_from` и `params.period_to`. Значения, не использующие эти переменные, SHALL вычисляться как раньше.

#### Scenario: Параметр с периодом
- **WHEN** у источника `params = {"from": "=period_from"}`, а запуск идёт за `yesterday`
- **THEN** в запрос подставляется начало вчерашнего дня в том же текстовом формате, что даёт `=today()`

#### Scenario: Параметр без периода
- **WHEN** у источника `params = {"d": "=today()"}`
- **THEN** значение то же, что до изменения

#### Scenario: Период в SQL
- **WHEN** `xf.sql` фильтрует `where ts >= (select period_from from _params)` за `yesterday`
- **THEN** в результат попадают только строки начиная со вчерашнего дня
