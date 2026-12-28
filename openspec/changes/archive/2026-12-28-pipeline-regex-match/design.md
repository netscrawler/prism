# Design

## Context

D11.14.3, замечание № 037. Сверены xf.regex.match в crates/duckle-mcp/catalog.json, frontend/src/workflow-ui/fields/manifest-synth.ts и build_string с apply_col_expr в crates/duckdb-engine/src/plan/builders.rs Duckle 6ebfa4a6. Cargo.toml указывает MIT или Apache-2.0 и duckdb «1.1». Используем имеющийся в Prism duckdb-go/v2 v2.20000.0 без переноса исходников Duckle.

## Goals / Non-Goals

Узел получает одну таблицу table от прямого родителя и выдаёт одну под output либо ID узла. Сохраняет строки. Фильтрация, извлечение и замена по шаблону в карточку не входят.

## Decisions

- Расширить общую форму строковых операций справа в «Схеме» по docs/ui/style.md и docs/ui/reference.html. После column доступны многострочный pattern и имя output_column. Подсказка Duckle `<column>_matches` не задаёт фактическое имя по умолчанию. Как у xf.text.replace, отсутствие имени означает замену поля, явное имя добавляет поле справа. Объяснить это в форме.
- До пробы и запуска проверять pattern длиной 1–1024 кодовых точки без NUL, сохраняя пробелы и переносы. После ограничения длины использовать regexp/syntax.Parse с syntax.Perl без построения программы. Браузерный RegExp понимает другой диалект.
- В StringRule использовать существующий Pattern. Выполнять regexp_matches над column::VARCHAR с явным COLLATE C и связанным параметром. Этим сохраняем регистр даже при COLLATE NOCASE. Применить общую защиту имён и вывод ошибок xf.text.replace в projectRun и клиенте.

### Пример

В orders(id INTEGER, tag VARCHAR) ищем `A[0-9]+` в tag. Первые две колонки задают вход. Для output_column = found ожидается вся таблица с found BOOLEAN. Без output_column результат состоит из id и tag BOOLEAN со значениями из found.

| id | tag | found |
|---|---|---|
| 1 | 'xA12!' | TRUE |
| 2 | 'a12' | FALSE |
| 3 | 'A' | FALSE |
| 4 | '' | FALSE |
| 5 | NULL | NULL |

Выражение `[` отклоняется до пробы. Имя результата ID вызывает duplicate_field даже на пустом входе.

## Risks / Trade-offs

- Работает пересечение синтаксиса Go и RE2 в DuckDB. Go отклоняет `\C`, тогда как `(?<name>A)` проходит предварительный разбор и отклоняется текущим DuckDB. Вернуть string_failed без текста движка или выражения, сохранить лимиты и отмену.
- Миграций нет. При откате прежняя версия не распознает новый узел.
