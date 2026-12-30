# Design

## Context

D11.16.6, № 037. Сверены форма в frontend/src/workflow-ui/fields/manifest-synth.ts и build_datetime в crates/duckdb-engine/src/plan/builders.rs Duckle 6ebfa4a6 (MIT или Apache-2.0). Все 12 значений unit проверены запросами date_trunc на duckdb-go/v2 v2.20000.0 из Prism. Перенос кода Duckle не требуется.

## Goals / Non-Goals

Усечение сохраняет число строк. Группировка по полученному полю выполняется отдельным шагом. Строки предварительно разбирает xf.dt.parse.

## Decisions

- Переиспользовать схему одного поля xf.dt.extract и DateTimeUnits. Восемь интервалов xf.dt.add не покрывают dayofweek, isodow, dayofyear и epoch. В date_trunc первые три означают начало дня, последний означает начало секунды. В правой панели «Схемы» показать фактическое действие этих вариантов по docs/ui/style.md и docs/ui/reference.html. Пустое имя в форме означает отсутствие output_column в DSL.
- Применить date_trunc в DuckDB к календарному значению. Для TIMESTAMPTZ использовать существующее преобразование в UTC и восстановление типа момента как в xf.dt.add, чтобы зона сессии не влияла на результат.
- Для sales(id INTEGER, sold TIMESTAMP) со строками (1, 2024-05-05 13:15:55.989) и (2, NULL) при column=sold, unit=week, output_column=monday, output=weeks получаем weeks(id, sold, monday TIMESTAMP) со строками (1, 2024-05-05 13:15:55.989, 2024-04-29 00:00:00) и (2, NULL, NULL). Имя ID даёт duplicate_field.

## Risks / Trade-offs

- Начало недели может попасть в предыдущий год. Проверять представимость результата в JSON пробы (годы 0000–9999) так же, как при сдвиге даты.
- Миграций нет. При откате прежняя версия не знает новый ID.

При проверке границ выяснилось, что неявное преобразование TIMESTAMP_NS в TIMESTAMP может округлить значение до следующего дня. Для усечения нужно отбросить остаток меньше микросекунды с округлением вниз, в том числе до 1970 года. Бесконечные значения нужно отклонять до перевода в UTC, поскольку epoch_us возвращает для них NULL.
