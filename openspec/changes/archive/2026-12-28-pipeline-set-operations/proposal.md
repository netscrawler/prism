# Proposal

## Why

D11.06 закрывает четыре базовые операции № 037. Автор сможет объединить выгрузки и сравнить состав строк двух или трёх таблиц без SQL и Lua.

## What Changes

- Добавить в «Обработку» xf.union, xf.unionall, xf.intersect и xf.except.
- Сохранять порядок таблиц и способ сопоставления столбцов в свойствах узла.
- Одинаково проверять схему и вычислять результат в пробе и запуске.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `pipeline-components` — четыре записи общего реестра и их схемы.
- `report-dsl-v2` — порядок и выбор прямых входов.
- `pipeline-execution` — выравнивание столбцов и сравнение строк.
- `ui-component-forms` — доступная настройка таблиц и режима сопоставления.

## Impact

Затронуты internal/component, internal/dsl, internal/pipeline, internal/processor/duck, каталог API, редактор отчёта, тесты и документация. Без новых зависимостей, маршрутов и миграций.
