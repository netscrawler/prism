# Design

## Context

- Ветка `exportV2`: модели `internal/models/layout.go` (`Layout`, `Block`, `GridPosition`, `TableBlock`, `ChartBlock`, `CondRule`…), реестр `internal/layout/registry.go` (`Definition{DefaultSize, AllowAutoHeight, Validate}`), координаты `x/y/w/h` и `pack.go`. Берём идею реестра и поля блоков, не берём координаты, `raw_html`, `Order`, `Template` (раздел 21 ТЗ экспорта).
- В master старый экспортёр `internal/exporter` (wkhtmltopdf, go-template) работает до S2.7, поэтому новый движок — отдельный пакет.
- Требования — `docs/export/requirements.md` §5–9, §19.

## Goals / Non-Goals

**Goals:** модели, реестр, генерация JSON Schema, проверка структуры схемой.

**Non-Goals:** проверки, которым нужен контекст (таблицы входов, CEL, матрица форматов, дубли `id`) — E1.2; рендеры — E1.5+.

## Decisions

### D1. Пакеты
`internal/export/table` — `Table{Columns []Column; Rows [][]any}`, `Type` и преобразование значений в CEL (`ToCEL`). Строки — срезы в порядке колонок, а не `map[string]any`: порядок колонок нормативен (EXP-TBL-01). `internal/export/layout` — модели, реестр, схема.

### D2. Реестр
`layout.Register(BlockDef{Type, Schema func() *Schema, Formats map[Format]bool})` и `layout.RegisterChart(ChartDef{Kind, Fields []Field, Native bool})`. `Formats` — строка матрицы EXP-OUT-02 для блока; `Native` — есть ли нативная диаграмма Excel (используется в E2.2). Регистрация в `init()` файлов блоков. Все рендеры читают реестр.

### D3. JSON Schema
Схема строится программно из реестра в структуру `map[string]any` и сериализуется (`layout.JSONSchema() []byte`). Блоки — `oneOf` с дискриминатором `type`, графики — `oneOf` по `kind`; `additionalProperties:false` везде. Для проверки используется `santhosh-tekuri/jsonschema/v6` (2020-12, ошибки с JSON Pointer). Ручной файл схемы отвергнут требованием EXP-REG-01.

Серверная проверка дополнительно декодирует описание в модель Go и проверяет сумму `w` в каждой строке. Целочисленные поля в JSON записываются целыми литералами, например `6`.

### D4. Палитра
`layout.Palette` — упорядоченный список не меньше 10 именованных цветов с проверкой контраста текста (WCAG AA для `fg` на `bg` пресетов) в тесте; значения выбирает исполнитель (EXP-LEFT). Пресеты условного форматирования (`style`) — именованные пары `bg/fg` из палитры.

### D5. Имя файла
`layout.CleanFileName(s, fallback string) string`: берёт базовое имя, удаляет CR/LF и управляющие символы, `..`; пустое → `fallback`.

## Risks / Trade-offs

- [Генерация схемы руками в коде громоздкая] → схема каждого блока описывается рядом с моделью, а общий тест сверяет, что каждое поле Go-структуры есть в схеме.
