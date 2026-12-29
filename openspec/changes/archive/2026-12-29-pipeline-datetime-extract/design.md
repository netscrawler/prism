# Design

## Context

D11.16.3, № 037. Сверены TIME_UNITS и unitField в frontend/src/workflow-ui/fields/manifest-synth.ts и build_datetime в crates/duckdb-engine/src/plan/builders.rs Duckle 6ebfa4a6 (MIT или Apache-2.0). Prism использует установленный duckdb-go/v2 без переноса исходников.

## Goals / Non-Goals

Извлекать одно число из типизированного поля. Разбор строк остаётся в xf.dt.parse, смена зоны и отдельная операция Unix-времени относятся к другим подкарточкам.

## Decisions

- Переиспользовать проверку физического типа и проекцию StringRule из xf.dt.format. Вызывать date_part по закрытому списку unit с day по умолчанию, чтобы произвольный SQL не попадал в выражение. DATE трактовать как полночь, TIMESTAMP сохранять как есть, TIMESTAMPTZ переводить в UTC до извлечения. Так календарные части не зависят от зоны сессии.
- Для orders(id, created DATE) со строками (1, 2024-02-29), (2, NULL) при column=created, unit=quarter, output_column=q и output=quarters таблица quarters(id, created, q) содержит (1, 2024-02-29, 1), (2, NULL, NULL). Имя ID даёт duplicate_field.
- В общей правой панели «Схемы» по docs/ui/style.md и docs/ui/reference.html использовать штатный список с подписями на русском. Явно различить воскресенье с номерами 0 и 7 и подписать секунды Unix. Сохранять коды Duckle в DSL.

## Risks / Trade-offs

- Потеря дробных секунд epoch при приведении к целому → проверить отрицательную дробь и тип следующего SQL.
- Подмена входного типа на пустой таблице → проверить тип до выполнения проекции. Сохранить экранирование имён, отмену и лимиты.
- Миграций нет. При откате прежняя версия не знает новый ID.
