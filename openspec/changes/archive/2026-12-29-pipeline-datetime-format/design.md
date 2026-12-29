# Design

## Context

D11.16.2, № 037. Сверены build_datetime (crates/duckdb-engine/src/plan/builders.rs) и synthDateTimeTransform (frontend/src/workflow-ui/fields/manifest-synth.ts) Duckle 6ebfa4a6. Лицензия MIT или Apache-2.0. Prism использует установленный duckdb-go/v2 v2.20000.0 без переноса исходников.

## Goals / Non-Goals

xf.dt.format принимает table одного прямого входа и отдаёт одну таблицу под output либо ID узла. Разбор текста остаётся в xf.dt.parse, выбор часового пояса относится к отдельной операции.

## Decisions

- В правой панели «Схемы» по docs/ui/style.md и docs/ui/reference.html использовать общую форму table, column, format и output_column. Шесть примеров DateTimeFormats вместо свободного шаблона Duckle позволяют проверить ввод до исполнения и передать результат в xf.dt.parse.
- Использовать общую проекцию StringRule и strftime над типизированным полем. DATE и TIMESTAMP не содержат смещения. Для TIMESTAMPTZ явно брать календарные поля UTC, при %z писать +00:00. Время в тексте имеет точность до секунд.
- Для orders(id, day DATE) со строками (1, 2024-02-29), (2, NULL) при column=day, format=%d.%m.%Y и output_column=label получается orders_text(id, day, label) при output=orders_text со строками (1, 2024-02-29, '29.02.2024'), (2, NULL, NULL). Имя ID даёт duplicate_field.

## Risks / Trade-offs

- Зона сессии способна сдвинуть дату → проверить переход суток и обратный разбор момента.
- Неявное преобразование текста или присвоение зоны → проверить тип даже на пустой таблице. Сохранить экранирование имён, лимиты и отмену.
- Миграций нет. При откате прежняя версия не знает новый ID.
