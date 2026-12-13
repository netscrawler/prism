# Proposal

## Why

Отчёт v1 — неявный линейный конвейер `queries → pipeline.steps → exports`, который визуальному редактору не на что опереть: нет графа, каталога компонентов со схемами и редакторских метаданных. DSL v2 описывает отчёт графом узлов «источник → преобразование → проверка → выход», а реестр компонентов становится единственным источником схем и правил. Этап SYS-2, изменение S2.1.

## What Changes

- DSL v2 — JSON-объект со `schema_version: 2`: `name`, `title`, `active`, `evaluation`, `dedup`, `uses_period` (bool, по умолчанию `true`), `default_period`, `parameters`, `history`, `live`, `nodes`, `recipients`, `crons`, `x-ui`. Полей `queries`, `pipeline`, `exports`, `access_from_lk` нет (SYS-DSL-01). Поля `parameters`, `history`, `live` получают схемы в своих изменениях (S3.1, E5.1, E6.1); до этого их появление — ошибка неизвестного поля.
- Узел `{id, component, inputs?, output?, connection?, properties}`: `id` `[a-z0-9_]{1,64}`, `output` — имя таблицы 1–128 символов Unicode без управляющих, по умолчанию `id` (SYS-DSL-02).
- Правила графа: ацикличен; узел без входов — только источник; выходы `snk.*` не бывают входами; хотя бы один `snk.report`; статический конфликт имён `output` во входах одного узла — `table_name_conflict` с путями обоих узлов; `_params` как `output` запрещён (SYS-DSL-03, SYS-PAR-03).
- `x-ui` — непрозрачный объект до 256 KiB, хранится и версионируется без проверки содержимого и не влияет на исполнение (SYS-DSL-04). Ссылки на таблицы внутри SQL и Lua не разбираются (SYS-DSL-05).
- Реестр компонентов: имя `<вид>.<имя>`, вид `source|transform|check|sink`, заголовок, описание, JSON Schema свойств 2020-12, правила входов, нужен ли `connection` и какого вида, число выдаваемых таблиц. Компоненты: `src.metabase`, `src.appmetrica`, `src.jira`, `src.postgres`, `src.prometheus`, `src.grafana_alerts`, `src.zabbix`, `src.http`, `xf.sql`, `xf.lua`, `qa.assert`, `snk.report` (SYS-CMP-01..06).
- Схема `snk.report` и проверка `layout` — из реестра движка экспорта (`Validate` из E1.2) с таблицами входов узла (SYS-EXP-01..03).
- Валидатор DSL v2 и JSON Schema отчёта строятся из реестра; неизвестный компонент или свойство — ошибка с JSON Pointer; строгий JSON: дубли ключей, неизвестные поля, неверные типы и enum отклоняются (LK-LIFE-10).
- **BREAKING** для бота: признак «использует период» больше не угадывается по `period_` в params, а берётся из `uses_period`.

Требования: SYS-DSL-01..05, SYS-CMP-01..06 (схемы), SYS-EXP-01..03, LK-LIFE-10. Приёмка: S04, S12.

## Capabilities

### New Capabilities
- `report-dsl-v2`: формат описания отчёта v2 — граф узлов, правила графа, `x-ui` и строгий разбор JSON.
- `pipeline-components`: реестр компонентов узлов, их схемы свойств, правила входов и подключений.

### Modified Capabilities
- `report-period`: выбор периода в боте определяется явным признаком `uses_period`, а не текстом params.

## Impact

- Код: новые пакеты `internal/dsl` (модель v2, разбор, валидатор графа) и `internal/component` (реестр). Реестр видов подключений (S1.1) и реестр движка экспорта (E1.1) — источники схем.
- Хранение и исполнение пока v1: модель v2 используется валидатором, `ctl` и хранением в S2.2.
- Предпосылки: S1.1 и EXP-1…EXP-3 в архиве.
