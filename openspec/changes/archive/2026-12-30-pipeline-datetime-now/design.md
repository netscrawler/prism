# Design

## Context

D11.16.9, № 037. Сверены build_dt_now в crates/duckdb-engine/src/plan/builders.rs и форма frontend/src/workflow-ui/fields/manifest-synth.ts в Duckle 6ebfa4a6 (MIT или Apache-2.0). У Duckle одна входная таблица, начальное имя loaded_at и TIMESTAMP. Код не переносим.

## Goals / Non-Goals

Отметить все строки временем одного расчёта. Выбор зоны и преобразование времени Unix остаются отдельными операциями.

## Decisions

- «Момент расчёта» (xf.dt.now) получает таблицу table единственного прямого входа. Выдаёт одну таблицу под output либо ID узла. Как у xf.uuid, в правой панели «Схемы» по docs/ui/style.md и docs/ui/reference.html нужны «Входная таблица», «Новое поле» (column, начальное loaded_at) и «Выходная таблица». Обязательны table и column. Пустое имя при правке вызывает ошибку.
- Использовать snap.RunTime из internal/pipeline. Runner.run уже задаёт время один раз, если оно отсутствует. Чтение часов DuckDB отдельно в каждом узле может дать разные значения в ветвях. Перевести момент в UTC перед записью TIMESTAMP с микросекундной точностью, чтобы местная зона сессии не меняла дату.
- Переиспользовать добавление поля через executeColumns, проверку имён без учёта регистра ASCII и путь xf.uuid для Lua без столбцов. Материализация сохраняет физические типы и число строк, включая ноль.
- Пример для `{"id":"stamped","component":"xf.dt.now","inputs":["orders"],"properties":{"table":"orders","column":"loaded_at"}}`. При времени 2026-12-30T01:15:00+03:00 из orders(id INTEGER) со строками (7), (NULL) получаем stamped(id, loaded_at TIMESTAMP) со строками (7, 2026-12-29 22:15:00), (NULL, 2026-12-29 22:15:00). При исходном LOADED_AT узел возвращает duplicate_field.

## Risks / Trade-offs

- В разных пробах и запусках время может отличаться. Сравнивать их с явно заданным временем расчёта.
- Миграций нет. При откате прежняя версия не знает новый ID.
