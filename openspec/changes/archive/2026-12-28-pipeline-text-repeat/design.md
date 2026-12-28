# Design

## Context

D11.15.6, замечание № 037. Сверены crates/duckle-mcp/catalog.json и build_text_repeat в crates/duckdb-engine/src/plan/builders.rs Duckle 6ebfa4a6. В Cargo.toml указаны duckdb 1.1 и лицензия MIT OR Apache-2.0. Prism использует duckdb-go/v2 v2.20000.0. Код Duckle не переносим.

## Goals / Non-Goals

Проба и запуск используют одну строковую операцию. Разделитель, динамический счётчик из другой колонки и повтор строк таблицы вне задачи.

## Decisions

- Расширить StringRule вызовом repeat после CAST к VARCHAR. Как в Duckle, при пропуске count использовать 2 и отличать его от явного 0. В Prism ошибочный count отклоняется, чтобы автор мог его исправить.
- Проверять strlen(value) × count до repeat общим ограничением замен текста. Порог 1 048 576 байт допускает до 1 048 576 повторов однобайтового значения. Большее число не даёт допустимого результата ни для одной непустой строки. Ограничение count также защищает расчёт размера от переполнения.
- В Duckle появляется поле с суффиксом _repeated. В Prism использовать правило xf.text.reverse и xf.text.padding и их общую форму FieldList на «Схеме» по docs/ui/style.md и docs/ui/reference.html. Без output_column заменить поле в результате, с явным свободным именем добавить справа.

### Пример

Для orders(id INTEGER, code VARCHAR) задать column = code. Без output_column получаем id и code, с output_column = repeated исходные id и code и новое поле repeated. В таблице приведены два отдельных запуска.

| id | Входное code | count опущен | count = 0 |
|---|---|---|---|
| 1 | « я🌐» | « я🌐 я🌐» | пустая строка |
| 2 | пустая строка | пустая строка | пустая строка |
| 3 | NULL | NULL | NULL |

На пустой таблице сохранить те же схемы. При output_column = ID вернуть duplicate_field. Число 42 при count = 3 даёт VARCHAR «424242». Строковый count в DSL отклоняется.

## Risks / Trade-offs

- Рост объёма таблицы при больших значениях → сохранить отмену и ограничения пробы помимо проверки каждой ячейки.
- Миграций нет. При откате прежняя версия не распознает новый узел.
