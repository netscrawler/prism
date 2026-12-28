// Package document привязывает данные к layout до рендера.
package document

import (
	"time"

	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/export/table"
)

// Doc содержит общие данные для всех рендеров.
type Doc struct {
	Page layout.Page
	Tabs []Tab

	clickErr error
	linkErr  error
}

// PageContext содержит данные узла и запуска для разрешения layout.
type PageContext struct {
	NodeIndex  int
	Preview    bool
	PeriodFrom time.Time
	PeriodTo   time.Time
	Params     map[string]any
	Title      string
	RunTime    time.Time
	Location   *time.Location
}

// Tab содержит строки одной вкладки или строки layout без вкладок.
type Tab struct {
	ID    string
	Title string
	Rows  []Row
}

// Row сохраняет порядок блоков.
type Row struct {
	Blocks []Block
}

// Block содержит общие свойства блока и данные выбранного вида.
type Block struct {
	ID       string
	Type     layout.BlockType
	Width    int
	HeightPX int
	Title    string
	Source   string

	Table   *TableView
	Metric  *MetricView
	Chart   *ChartView
	Text    *TextView
	Heading *HeadingView
	Divider *Divider
	Click   *ClickBlock
}

// TableView содержит колонки, данные и итоги таблицы.
type TableView struct {
	Columns    []layout.Column
	BarColors  []string // HEX цветов мини-баров в порядке Columns.
	Groups     []Group
	Totals     map[string]Cell
	TotalLabel string
	Shown      int
	Total      int
	LimitNote  string
	Cells      [][]Cell
	AllCells   [][]Cell
	Clickable  bool
}

// Group содержит заголовок и итоги одной группы. Подзаголовок показывают, если Cells не пуст.
type Group struct {
	Title      string
	Cells      [][]Cell
	AllCells   [][]Cell
	Totals     map[string]Cell
	TotalLabel string
}

// Cell хранит исходное значение и его оформление для всех форматов.
type Cell struct {
	Raw    any
	Text   string
	Style  Decoration
	Bar    *float64
	NumFmt string
}

// Decoration содержит вычисленный стиль ячейки.
type Decoration struct {
	BG     string
	FG     string
	Bold   bool
	Italic bool
}

// MetricView содержит значение метрики, подпись, сравнение и мини-график.
type MetricView struct {
	Label string
	Value Cell
	Delta *MetricDelta
	Spark *SparkView
}

// MetricDelta содержит абсолютную разницу и относительную долю при ненулевой базе.
type MetricDelta struct {
	Absolute Cell
	Relative *Cell
	Color    string
}

// SparkView содержит исходные точки мини-графика и типы их координат.
type SparkView struct {
	XType  table.Type
	YType  table.Type
	Points []SparkPoint
}

// SparkPoint хранит значения координат в порядке входной таблицы.
type SparkPoint struct {
	X any
	Y any
}

// ChartView содержит данные и оформление графика.
type ChartView struct {
	Kind       layout.ChartKind
	XType      string
	Legend     string
	Height     string
	Stacked    bool
	Horizontal bool
	Series     []Series
	Categories []any
	Gauge      *ChartGauge
	Formats    ChartFormats
	Location   *time.Location
	Clickable  bool
}

// ChartFormats задаёт представление полей общей для графика проекции.
type ChartFormats struct {
	X, Y, Size, Value, Label, Parent, Source, Target format.Spec
}

// Series описывает ряд графика.
type Series struct {
	Title  string
	Color  string
	As     string
	Axis   string
	Format format.Spec
	Points []ChartPoint
}

// ChartPoint содержит исходные поля точки, предусмотренные схемой вида графика.
type ChartPoint struct {
	X        any
	Y        any
	Size     any
	Value    any
	Label    any
	Parent   any
	Source   any
	Target   any
	RowIndex int
}

// ChartGauge содержит одно значение и диапазоны индикатора.
type ChartGauge struct {
	Title      string
	Value      any
	Min        float64
	Max        float64
	Thresholds []layout.Threshold
	Format     format.Spec
}

// TextView содержит текст блока.
type TextView struct {
	Text     string
	markdown []MarkdownBlock
}

// Markdown возвращает авторскую разметку с раскрытыми текстовыми подстановками.
func (view TextView) Markdown() []MarkdownBlock {
	if view.markdown != nil {
		return view.markdown
	}

	return ParseMarkdown(view.Text)
}

// HeadingView содержит текст заголовка.
type HeadingView struct {
	Text string
}

// Divider представляет разделитель блоков.
type Divider struct{}
