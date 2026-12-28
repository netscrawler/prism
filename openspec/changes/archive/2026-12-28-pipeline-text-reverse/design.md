# Design

## Context

D11.15.5, замечание № 037. В Duckle 6ebfa4a6 build_text_reverse из crates/duckdb-engine/src/plan/builders.rs применяет reverse после CAST к VARCHAR. В Cargo.toml указаны duckdb 1.1 и лицензия MIT OR Apache-2.0. Prism использует duckdb-go/v2 v2.20000.0. Код Duckle не переносим.

## Goals / Non-Goals

Использовать существующий путь строковых операций для пробы и запуска. Дополнительные режимы разворота и нормализация Unicode вне задачи.

## Decisions

- Добавить вызов reverse в StringRule рядом с xf.trim. Разворот по кодовым точкам на Go разделил бы букву и ударение. DuckDB сохраняет их вместе, как и проверенные составные эмодзи. Это правила конкретной функции без гарантии полного соответствия UAX #29. В ASCII-строке A\r\nB получится B\n\rA.
- Duckle добавляет по умолчанию поле с суффиксом _reversed. Для единообразия с xf.trim используем правило Prism. Без output_column заменить поле в результате, со свободным именем добавить справа. Использовать общую форму FieldList в панели «Схемы» по docs/ui/style.md и docs/ui/reference.html.

### Пример

Для orders(id INTEGER, code VARCHAR) задать column = code. Без output_column ожидаются id и code, с output_column = reversed ожидаются исходные id и code и новое поле reversed. Во второй строке ударение задано отдельной кодовой точкой U+0301.

| id | Входное code | Новое code или reversed |
|---|---|---|
| 1 | « яА» | «Ая » |
| 2 | «яé👩‍💻👍🏽» | «👍🏽👩‍💻éя» |
| 3 | пустая строка | пустая строка |
| 4 | NULL | NULL |

На пустой таблице сохранить те же схемы. При output_column = ID вернуть duplicate_field. Для числового значения 120 проверить VARCHAR «021» в следующем SQL. В DSL числовой column вместо имени отклоняется.

## Risks / Trade-offs

- Правила Unicode могут измениться при обновлении DuckDB. Закрепить примеры регрессионными тестами.
- Миграций нет. При откате прежняя версия не распознает новый узел.
