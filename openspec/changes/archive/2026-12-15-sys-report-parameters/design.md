# Design

## Context

- `evaluator.EvalStr(ctx, expr, from, to)` вычисляет `=`-параметры источников с `period_from`/`period_to`; `Evaluate` — условие отчёта. Исполнитель графа, `duck.Session`, Lua — S2.3–S2.4. Решение пользователя (сверка ТЗ, раздел 28 ТЗ ЛК): явный `uses_period` и период в SQL/Lua.
- Предпосылки: архивирован SYS-2. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Пакет `internal/params`
`Validate(decls []Decl, raw map[string]json.RawMessage) (Values, []FieldError)` — единственная функция проверки (ЛК, бот, cron, публичная ссылка, ctl, превью). `Resolve(decls, raw, source) (Snapshot{Values, Sources map[name]Source})` — подставляет default и помечает источник. Значения — Go-типы по `type` (`time.Time` для дат, `int64`, `float64`, `bool`, `string`). Схема объявлений и проверки `default`, `enum`, `pattern` (компиляция `regexp` RE2) — в `dsl.Validate` (S2.1) через этот пакет.

### D2. `_params`
`duck.Session` создаёт `_params` одной строкой с типизированными столбцами до первого SQL-узла (только если в отчёте есть SQL-узлы); при `uses_period` добавляются `period_from`, `period_to` (`TIMESTAMPTZ`). Значения вставляются через параметризованный `INSERT`/Appender, текст SQL узлов не меняется.

### D3. CEL и Lua
`evaluator` получает `params` как `map(string, dyn)` в activation `EvalStr` и `Evaluate`. Lua: глобальная таблица `params` только для чтения (метатаблица с `__newindex` = ошибка), включая период.

### D4. Крон, ссылка, бот
Проверка «обязательный без default» — функция `params.RequiresRequest(decls) bool`; вызывается при сохранении связи с кроном (`ctl apply` сейчас, ЛК в L6.1/L5.x), при создании публичной ссылки (L7.7) и в боте перед запуском.

## Risks / Trade-offs

- [`_params` пустой при отсутствии объявлений] → таблица создаётся только с периодом, если `uses_period`; без того и другого — не создаётся.
