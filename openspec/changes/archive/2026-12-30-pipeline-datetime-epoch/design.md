# Design

## Context

D11.16.10, № 037. Сверены build_dt_epoch в crates/duckdb-engine/src/plan/builders.rs, тесты execution.rs и форма frontend/src/workflow-ui/fields/manifest-synth.ts в Duckle 6ebfa4a6 (MIT или Apache-2.0). Используем установленный duckdb-go/v2 v2.20000.0 без переноса кода Duckle.

## Goals / Non-Goals

Преобразовать одно поле в обе стороны в секундах. Сохранить поведение xf.dt.extract. Строковые даты разбирает xf.dt.parse, единица времени не определяется по величине числа.

## Decisions

- «Время Unix» (xf.dt.epoch) получает table единственного прямого входа и column. В правой панели «Схемы» по docs/ui/style.md и docs/ui/reference.html использовать штатные поля выбора таблицы и столбца, «Направление» (mode, to по умолчанию или from), «Имя результата» (output_column) и «Выходная таблица» (output). Сохранить соглашения Prism о замене без output_column и имени таблицы по ID узла без output.
- Использовать StringRule и его Mode. Для to переиспользовать расчёт epoch из xf.dt.extract с проверкой конечности входа. DATE задаёт полночь, TIMESTAMP сохраняет календарное время, TIMESTAMPTZ переводится в UTC. Такой контракт исключает неявный разбор текста Duckle с потерей смещения.
- Для from проверять физический тип до чтения строк. Подходят table.Integer и table.Number, включая HUGEINT, UHUGEINT, DECIMAL, FLOAT и DOUBLE. В DuckDB восстановить TIMESTAMP через make_timestamp из числа микросекунд, округлённого до ближайшего целого, ровно половину округлять от нуля. Приведение к BIGINT секунд в Duckle теряет дробную часть, а to_timestamp возвращает тип с зоной. Проверять итоговый год 0000–9999 как в других узлах дат.
- Пример для events(id INTEGER, sec DECIMAL(8,3)) со строками (1, −0.125), (2, NULL). При column=sec, mode=from, output_column=ts, output=dates получаем dates(id, sec, ts TIMESTAMP) со строками (1, −0.125, 1969-12-31 23:59:59.875000), (2, NULL, NULL). Имя ID даёт duplicate_field.

## Risks / Trade-offs

- Потеря точности → обрабатывать DECIMAL без перехода через DOUBLE. Для FLOAT и DOUBLE точность ограничена представлением входа. Проверить дроби с обоими знаками и границы года.
- Переполнение и неконечные значения → возвращать безопасную ошибку узла без исходных данных.
- Миграций нет. При откате прежняя версия не знает новый ID.
