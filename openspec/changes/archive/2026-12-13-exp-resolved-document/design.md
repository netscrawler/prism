# Design

## Context

- `exportV2:internal/exporter/condfmt` — `Formatter` над `RowEngine` с `Decoration{BG,FG,Bold,Italic}`; `internal/layout/resolve.go` — привязка блоков к датасету. Берутся как основа, модели — из E1.1, форматирование — E1.3, CEL — E1.2.
- Предпосылки: архивированы E1.1–E1.3. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Структура документа
`document.Doc{Page, Tabs []Tab}`, `Tab{ID, Title, Rows []Row}`, `Row{Blocks []Block}`, блоки — разрешённые варианты: `TableView{Columns, Groups []Group, Totals, Shown, Total int, Cells [][]Cell}`, где `Cell{Raw any; Text string; Style Decoration; Bar *float64; NumFmt string}`; `MetricView`, `ChartView{Kind, XType, Series []Series, Categories}`, `TextView` (разобранный ограниченный markdown, E1.5), `HeadingView`, `Divider`. В `Cell` и текст, и исходное значение, и код числового формата: html берёт `Text`, xlsx — `Raw` + `NumFmt`, и тексты совпадают по E1.3.

### D2. `Resolve(ctx, tables, layout, pageCtx) (*Doc, error)`
`pageCtx` — период, параметры, заголовок, время запуска, часовой пояс. Блоки разрешаются по порядку; первая ошибка блока прерывает формат (EXP-ERR-01) и возвращается как `BlockError{Code, Path, Message}`.

### D3. Порядок вычислений таблицы
Сортировка → группировка → итоги по всем строкам групп → раскраска по всем строкам (`rows` в CEL — все строки) → обрезка до `limit`. Итоги и шкала считаются до обрезки, чтобы не зависеть от лимита.

`AllCells` содержит все оформленные строки для CSV. Видимое окно `Cells` использует те же ячейки. `count` считает значения, отличные от `null`.

### D4. Шкала
Интерполяция в пространстве OKLab (цвета палитры → OKLab → lerp → sRGB hex), результат — готовый hex, который html и xlsx пишут одинаково (EXP-CND-02).

Мини-бар нормируется по максимальному модулю значения в колонке. Знак определяет сторону от нуля.

### D5. Дельты и точки

Относительная дельта равна абсолютной, делённой на модуль значения сравнения. При нулевой базе выводится абсолютная дельта. Лимит графика в 5000 точек применяется к сумме точек всех серий.

## Risks / Trade-offs

- [Раскраска по 10 000+ строк CEL] → компиляция один раз, вычисление на строку — микросекунды; лимит запуска 5 минут.
