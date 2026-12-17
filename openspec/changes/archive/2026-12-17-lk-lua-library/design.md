# Design

## Context

- `lua_scripts(name, script)` и `ctl script save`; `lua.Manager.NewPluginFromName` загружает скрипт по имени. Версии, diff и реестр имён отчётов — L6.1–L6.2; граф зависимостей — L5.1.
- Предпосылки: архивированы ЛК-7, S5.1, EXP-5, EXP-6. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Компиляция
`parse.Parse` + `lua.Compile` из `gopher-lua` без создания VM — синтаксическая проверка без исполнения; ошибка парсера содержит строку. Тот же вызов используется валидатором отчёта для встроенного `script` (LK-LIFE-11).

### D2. Переиспользование механики отчётов
`script_versions(script_id, version, code, author_*, created_at, comment)`, `script_names(name_norm pk)`; diff — `dsl.Diff` над `{code}` (одно поле); откат — сохранение с текстом версии N. Сервис скриптов повторяет структуру сервиса отчётов, без общего абстрактного «версионируемого ресурса»: два использования не окупают абстракцию.

### D3. ctl
`ctl script` вызывает тот же сервис с `audit.Actor{Method: ctl}`.
