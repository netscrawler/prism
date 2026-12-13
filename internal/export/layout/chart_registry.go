package layout

// Виды графиков, доступные в layout.
const (
	ChartKindLine     ChartKind = "line"
	ChartKindArea     ChartKind = "area"
	ChartKindBar      ChartKind = "bar"
	ChartKindCombo    ChartKind = "combo"
	ChartKindScatter  ChartKind = "scatter"
	ChartKindBubble   ChartKind = "bubble"
	ChartKindPie      ChartKind = "pie"
	ChartKindDoughnut ChartKind = "doughnut"
	ChartKindFunnel   ChartKind = "funnel"
	ChartKindTreemap  ChartKind = "treemap"
	ChartKindHeatmap  ChartKind = "heatmap"
	ChartKindGauge    ChartKind = "gauge"
	ChartKindRadar    ChartKind = "radar"
	ChartKindSankey   ChartKind = "sankey"
)

func init() {
	x := Field{"x", fieldReference(), true}
	y := Field{"y", fieldReference(), true}
	label := Field{"label", fieldReference(), true}
	value := Field{"value", fieldReference(), true}
	splitBy := Field{"split_by", fieldReference(), false}
	series := Field{seriesField, nonEmptyArray(schemaRef(seriesField)), true}

	categoryFields := []Field{
		x,
		{Name: "stacked", Schema: Schema{schemaType: schemaBoolean}},
		{Name: "horizontal", Schema: Schema{schemaType: schemaBoolean}},
	}
	categoryForms := [][]Field{
		{series},
		{{Name: splitBy.Name, Schema: splitBy.Schema, Required: true}, value},
	}

	for _, def := range []ChartDef{
		{Kind: ChartKindLine, Fields: categoryFields, Alternatives: categoryForms, Native: true},
		{Kind: ChartKindArea, Fields: categoryFields, Alternatives: categoryForms, Native: true},
		{Kind: ChartKindBar, Fields: categoryFields, Alternatives: categoryForms, Native: true},
		{
			Kind: ChartKindCombo,
			Fields: []Field{
				x,
				{seriesField, nonEmptyArray(schemaRef("comboSeries")), true},
			},
			Native: true,
		},
		{Kind: ChartKindScatter, Fields: []Field{x, y, splitBy}, Native: true},
		{
			Kind: ChartKindBubble,
			Fields: []Field{
				x, y, {"size", fieldReference(), true}, splitBy,
			},
			Native: true,
		},
		{Kind: ChartKindPie, Fields: []Field{label, value}, Native: true},
		{Kind: ChartKindDoughnut, Fields: []Field{label, value}, Native: true},
		{Kind: ChartKindFunnel, Fields: []Field{label, value}},
		{
			Kind: ChartKindTreemap,
			Fields: []Field{
				label, value, {"parent", fieldReference(), false},
			},
		},
		{Kind: ChartKindHeatmap, Fields: []Field{x, y, value}},
		{
			Kind: ChartKindGauge,
			Fields: []Field{
				value,
				{"min", Schema{schemaType: schemaNumber}, true},
				{"max", Schema{schemaType: schemaNumber}, true},
				{"thresholds", nonEmptyArray(schemaRef("threshold")), true},
			},
		},
		{Kind: ChartKindRadar, Fields: []Field{label, series}, Native: true},
		{
			Kind: ChartKindSankey,
			Fields: []Field{
				{"source", fieldReference(), true},
				{"target", fieldReference(), true},
				value,
			},
		},
	} {
		RegisterChart(def)
	}
}

func nonEmptyArray(items Schema) Schema {
	schema := arraySchema(items)

	schema["minItems"] = 1

	return schema
}
