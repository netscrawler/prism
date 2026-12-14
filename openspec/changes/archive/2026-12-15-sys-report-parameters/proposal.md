# Proposal

## Why

Сейчас у отчёта есть только период. Чтобы один отчёт строился, например, по разным регионам или продуктам, нужны объявленные параметры с типами и проверкой на одной границе, доступные в выражениях, SQL и Lua без SQL-инъекции. Этап SYS-3, изменение S3.1.

## What Changes

- `parameters` в DSL v2: `{name, title?, description?, type, required?, default?, enum?, options_from?, minimum?, maximum?, pattern?}`; `name` — `[a-z][a-z0-9_]{0,63}`, уникально; типы `string`, `integer`, `number`, `boolean`, `date`, `datetime`; `enum` — для `string` и `integer`; `minimum`/`maximum` — для числовых, `date`, `datetime`; `pattern` (RE2) — для `string`; `default` проходит те же проверки; `options_from` (`{node, field}`) объявляется и взаимоисключается с `enum`, исполнение — E6.2; типа `secret` нет; период — не параметр; имена `period_from`, `period_to` зарезервированы (SYS-PAR-01).
- Одна функция проверки значений для всех путей (ЛК, бот, cron, публичная ссылка, ctl, превью): все ошибки сразу, коды `param_unknown`, `param_missing`, `param_type`, `param_enum`, `param_range`, `param_pattern`, путь `/params/<name>` (SYS-PAR-02).
- Значения доступны: в CEL параметров источников и `evaluation` — `params.<name>`; в SQL — однострочная таблица `_params`; в Lua — глобальная таблица `params`. У отчёта с `uses_period: true` в `_params` и `params` дополнительно `period_from` и `period_to` (`datetime`, `[from,to)`). Текстовой подстановки параметров в SQL нет (SYS-PAR-03).
- Источник значений: запуск из ЛК (включая `view`) — тело `params`; cron, публичная ссылка и бот — только значения по умолчанию. Отчёт с обязательным параметром без значения по умолчанию нельзя связать с кроном и для него нельзя создать публичную ссылку (422 `param_missing`); бот такой отчёт показывает, но отвечает, что он запускается только из ЛК. Снимок запуска хранит итоговые значения и источник каждого (`request|default`) (SYS-PAR-04).

Требования: SYS-PAR-01..04. Приёмка: S09 в части проверки, `_params`, `params`, бота и запрета связи с кроном (через `ctl apply`); запрет публичной ссылки — L7.7; A36 в части проверки параметров — полностью в S5.1 (запуск с `params` через API — L7.2).

## Capabilities

### New Capabilities
- `report-parameters`: объявленные параметры отчёта, их проверка, доступность в CEL, SQL и Lua и источник значений по пути запуска.

### Modified Capabilities
- `report-period`: период доступен также в SQL (`_params`) и Lua (`params`) у отчётов с `uses_period: true`.

## Impact

- Код: `internal/dsl` (схема `parameters`), новый `internal/params` (проверка, источник значений), `internal/pipeline` (`_params` в DuckDB, `params` в CEL и Lua), `internal/processor/lua` (глобальная таблица), бот (сообщение для обязательных параметров), `ctl apply` (запрет связи с кроном).
- Lua-песочница — `/security-review`.
- Предпосылки: SYS-2 в архиве.
