package layout

import (
	"net/url"
	"strings"

	"prism/internal/export/format"
)

// BlockType определяет вид блока.
type BlockType string

// Блоки, доступные в layout.
const (
	BlockTypeTable   BlockType = "table"
	BlockTypeChart   BlockType = "chart"
	BlockTypeMetric  BlockType = "metric"
	BlockTypeText    BlockType = "text"
	BlockTypeHeading BlockType = "heading"
	BlockTypeDivider BlockType = "divider"
)

// Block объединяет поля блока в плоском JSON. Допустимые поля задаёт схема вида.
type Block struct {
	TableOptions
	ChartOptions
	MetricOptions

	ID       string    `json:"id"`
	Type     BlockType `json:"type"`
	Width    int       `json:"w"`
	HeightPX int       `json:"height_px,omitempty"`
	Table    string    `json:"table,omitempty"`
	Title    string    `json:"title,omitempty"`
	Label    string    `json:"label,omitempty"`
	Text     string    `json:"text,omitempty"`
	OnClick  *OnClick  `json:"on_click,omitempty"`
}

// TableOptions описывает выбор, порядок и оформление данных таблицы.
type TableOptions struct {
	Columns     []Column          `json:"columns,omitempty"`
	Sort        []Sort            `json:"sort,omitempty"`
	Limit       *int              `json:"limit,omitempty"`
	GroupBy     string            `json:"group_by,omitempty"`
	Totals      map[string]string `json:"totals,omitempty"`
	Conditional []Condition       `json:"conditional,omitempty"`
}

// Column описывает представление значения колонки в таблице.
type Column struct {
	format.Spec

	Field string   `json:"field"`
	Title string   `json:"title,omitempty"`
	Width float64  `json:"width,omitempty"`
	Align string   `json:"align,omitempty"`
	Bar   *MiniBar `json:"bar,omitempty"`
}

// Sort задаёт колонку и направление сортировки.
type Sort struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc,omitempty"`
}

// MiniBar задаёт цвет мини-бара в колонке.
type MiniBar struct {
	Color string `json:"color,omitempty"`
}

// Condition оформляет ячейку или строку по условию либо по цветовой шкале.
type Condition struct {
	When    string      `json:"when,omitempty"`
	Target  string      `json:"target,omitempty"`
	Columns []string    `json:"columns,omitempty"`
	Style   string      `json:"style,omitempty"`
	BG      string      `json:"bg,omitempty"`
	FG      string      `json:"fg,omitempty"`
	Bold    *bool       `json:"bold,omitempty"`
	Italic  *bool       `json:"italic,omitempty"`
	Scale   *ColorScale `json:"scale,omitempty"`
}

// ColorScale задаёт цвета и границы шкалы для значений колонки.
type ColorScale struct {
	Field string   `json:"field"`
	Stops []string `json:"stops"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
}

// ChartKind определяет вид графика.
type ChartKind string

// ChartOptions содержит настройки графика и ссылки на поля таблицы.
type ChartOptions struct {
	Kind       ChartKind              `json:"kind,omitempty"`
	Legend     string                 `json:"legend,omitempty"`
	Height     string                 `json:"height,omitempty"`
	Stacked    bool                   `json:"stacked,omitempty"`
	Horizontal bool                   `json:"horizontal,omitempty"`
	X          string                 `json:"x,omitempty"`
	Y          string                 `json:"y,omitempty"`
	Series     []Series               `json:"series,omitempty"`
	SplitBy    string                 `json:"split_by,omitempty"`
	Value      string                 `json:"value,omitempty"`
	Size       string                 `json:"size,omitempty"`
	Parent     string                 `json:"parent,omitempty"`
	Min        *float64               `json:"min,omitempty"`
	Max        *float64               `json:"max,omitempty"`
	Thresholds []Threshold            `json:"thresholds,omitempty"`
	Source     string                 `json:"source,omitempty"`
	Target     string                 `json:"target,omitempty"`
	Formats    map[string]format.Spec `json:"formats,omitempty"`
}

// Series описывает ряд данных и его оформление.
type Series struct {
	Field string `json:"field"`
	Title string `json:"title,omitempty"`
	Color string `json:"color,omitempty"`
	As    string `json:"as,omitempty"`
	Axis  string `json:"axis,omitempty"`
}

// Threshold задаёт верхнюю границу и цвет диапазона индикатора.
type Threshold struct {
	To    float64 `json:"to"`
	Color string  `json:"color"`
}

// MetricOptions описывает значение, сравнение и мини-график метрики.
type MetricOptions struct {
	format.Spec

	Field   string `json:"field,omitempty"`
	Compare string `json:"compare,omitempty"`
	Good    string `json:"good,omitempty"`
	Spark   *Spark `json:"spark,omitempty"`
}

// Spark задаёт таблицу и поля мини-графика.
type Spark struct {
	Table string `json:"table"`
	X     string `json:"x"`
	Y     string `json:"y"`
}

// OnClick задаёт действие при выборе строки таблицы или точки графика.
type OnClick struct {
	Action string            `json:"action"`
	Param  string            `json:"param,omitempty"`
	Field  string            `json:"field,omitempty"`
	Report string            `json:"report,omitempty"`
	Params map[string]string `json:"params,omitzero"`
	URL    string            `json:"url,omitempty"`
}

// IsClickURL проверяет разрешённый адрес после подстановки значений строки.
func IsClickURL(address string) bool {
	target, err := url.Parse(address)

	return err == nil && target.Hostname() != "" &&
		(strings.EqualFold(target.Scheme, "http") || strings.EqualFold(target.Scheme, "https"))
}
