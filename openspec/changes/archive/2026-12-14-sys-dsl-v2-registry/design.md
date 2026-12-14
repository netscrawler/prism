# Design

## Context

- Модель v1 — `models.Report{Queries []Card, Pipeline *Pipeline, Exports []Export, ...}`, валидатор — `internal/service/report_validator.go`. Остаются до S2.2/S2.7.
- Реестр видов подключений с JSON Schema — S1.1; реестр и `Validate` движка экспорта, `FieldError` — E1.1–E1.2; `santhosh-tekuri/jsonschema/v6` и строгий декодер JSON (`httplib.Decode`, L1.1) уже есть.
- Предпосылки: архивированы S1.1 и EXP-1…EXP-3. Перед apply сверить с кодом (`/opsx:update`).

## Goals / Non-Goals

**Goals:** модель, реестр, схема, валидатор.

**Non-Goals:** хранение и `ctl` (S2.2), исполнение (S2.3+), параметры (S3.1), проверки ссылок на общие сущности и подключения в БД (S2.2 и L6.1 — в транзакции сохранения).

## Decisions

### D1. Модель
`dsl.Report` с полями SYS-DSL-01 и `Nodes []Node{ID, Component, Inputs, Output, Connection, Properties json.RawMessage}`; `XUI json.RawMessage`. Свойства хранятся сырыми и разбираются компонентом: реестр владеет их схемой и типом.

### D2. Реестр компонентов
`component.Def{Name, Kind, Title, Description, Schema func() map[string]any, Inputs{Min, Max, Ordered}, Connection{Required, Optional, Kinds []connection.Kind, Default string}, Outputs int (-1 — задаёт сам узел, xf.lua), Validate func(props, ctx) []FieldError}`. Схемы источников собираются из полей карточек v1 (`query`, `params`, `options`, `secret`, `card_uuid`) — по одному определению на тип, без общей «карточки». `snk.report`: схема = `layout.JSONSchema()` (E1.1), `Validate` вызывает `layout.Validate` с `output` входов.

### D3. Валидатор
`dsl.Validate(raw []byte, ctx) []FieldError`: строгий разбор (дубли ключей через токенизатор L1.1) → JSON Schema отчёта → граф (топосорт Кана: цикл, источник без входов, выход как вход, конфликт `output` по множеству входов каждого узла, `_params`) → `Validate` компонентов. Ошибки сортируются по `path`, `code`, максимум 100 с `truncated` (LK-LIFE-15).

### D4. JSON Schema отчёта
`dsl.JSONSchema()` собирает корень и `nodes.items` как `oneOf` по `component` со схемами из реестра. Ссылочный вид (общие сущности по имени) — по LK-RPT-01. Общий набор примеров `internal/dsl/testdata/{valid,invalid}` используется и здесь, и в L4.2.

### D5. uses_period в боте
Бот и сервис отчётов читают `uses_period` из DSL; функция `models.Report.UsesPeriod` (поиск `period_`) удаляется вместе с v1 в S2.7, а до того бот переходит на признак при переводе хранения в S2.2. Здесь — только поле, схема и MODIFIED-требование.

## Risks / Trade-offs

- [Схема `snk.report` большая] → она та же, что у движка, генерируется; дублирования нет.
