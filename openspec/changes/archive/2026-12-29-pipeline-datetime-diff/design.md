# Design

## Context

D11.16.4, № 037. Сверены TIME_UNITS и форма в frontend/src/workflow-ui/fields/manifest-synth.ts, build_date_diff в crates/duckdb-engine/src/plan/builders.rs и date_diff_computes_days в tests/execution.rs Duckle 6ebfa4a6 (MIT или Apache-2.0). Используем установленный в Prism duckdb-go/v2 без переноса чужого кода.

## Goals / Non-Goals

Получить целую разность для каждой строки. Разбор строк остаётся в xf.dt.parse. Вычисление дробной длительности и разность значений из разных строк выходят за рамки карточки.

## Decisions

- Узел xf.dt.diff читает table с одного прямого входа, выбирает start_column и end_column, добавляет output_column (по умолчанию date_diff) и выдаёт одну таблицу output либо ID узла. Замена поля потеряла бы одну из дат.
- Переиспользовать проверку физических типов и подготовку дат из xf.dt.extract для обоих операндов. DATE означает полночь, TIMESTAMP сохраняет календарное время, TIMESTAMPTZ переводится в UTC до расчёта. Применить DuckDB date_diff с закрытым списком unit из DateTimeUnits и day по умолчанию. Деление длительности на длину суток дало бы другой ответ при переходе через полночь.
- Для tickets(opened DATE, closed DATE) со строкой (2024-01-01, 2024-01-11) при start_column=opened, end_column=closed, output_column=days, output=ages получаем ages(opened, closed, days) со строкой (2024-01-01, 2024-01-11, 10). Имя OPENED даёт duplicate_field.
- В правой панели «Схемы» по docs/ui/style.md и docs/ui/reference.html использовать штатные поля выбора. В DuckDB для date_diff коды dayofweek, isodow и dayofyear считают дни, epoch считает секунды. Сохранить все 12 кодов Duckle, явно подписать совпадающие единицы. В xf.dt.extract у этих кодов остаётся прежний смысл.

## Risks / Trade-offs

- Тихое переименование при совпадении имён → проверить имя до выполнения SQL, включая имя по умолчанию. Проверить оба входных поля даже на пустой таблице и экранировать идентификаторы.
- Зависимость от зоны сессии → проверить смешанные типы у границы суток и тип результата в следующем SQL.
- Миграций нет. При откате прежняя версия не знает новый ID.
