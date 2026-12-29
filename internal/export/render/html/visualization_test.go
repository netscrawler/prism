package html

import (
	"bytes"
	"encoding/json/v2"
	"math"
	"strings"
	"testing"
	"time"

	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestVisualizationReportParity(t *testing.T) {
	const literal = "</script><img src=x>"

	data := table.Table{
		Columns: []table.Column{
			{Name: "team", Type: table.String},
			{Name: "count", Type: table.Integer},
		},
		Rows: [][]any{{literal, 0}, {"Б", nil}, {"В", 5}},
	}
	blocks := []layout.Block{
		{Type: layout.BlockTypeTable, Table: "stats", Width: 6},
		{
			Type:   layout.BlockTypeChart,
			Table:  "stats",
			Width:  6,
			Kind:   layout.ChartKindLine,
			X:      "team",
			Series: []layout.Series{{Field: "count"}},
		},
	}
	doc, err := document.Resolve(
		t.Context(),
		map[string]table.Table{"stats": data},
		layout.Layout{
			Rows: []layout.Row{{Blocks: blocks}},
		},
		document.PageContext{},
	)
	require.NoError(t, err)

	result, err := Render(doc)
	require.NoError(t, err)

	root, err := html.Parse(bytes.NewReader(result.HTML))
	require.NoError(t, err)

	grid, err := RenderVisualization(
		t.Context(),
		data,
		VisualizationOptions{},
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, []string{"team", "count"}, grid.Columns)
	require.Equal(
		t,
		[][]string{{literal, "0"}, {"Б", ""}, {"В", "5"}},
		grid.Rows,
	)

	rows := elementsWithAttr(root, "class", "table-row")
	require.Len(t, rows, len(grid.Rows))

	for i, row := range rows {
		var cells []string

		for cell := range row.ChildNodes() {
			if cell.Data == "td" {
				cells = append(cells, nodeText(cell))
			}
		}

		require.Equal(t, grid.Rows[i], cells)
	}

	line, err := RenderVisualization(
		t.Context(),
		data,
		VisualizationOptions{Kind: "line", X: "team", Y: "count"},
		nil,
	)
	require.NoError(t, err)
	require.Equal(
		t,
		[]Point{{literal, 0, 0}, {"Б", 1, nil}, {"В", 2, 5}},
		line.Points,
	)

	payload := nodeText(elementWithAttr(t, root, "type", "application/json"))
	require.NotContains(t, payload, literal)

	var opt struct {
		Axis struct {
			Data []string `json:"data"`
		} `json:"xAxis"`
		Series []struct {
			Name string    `json:"name"`
			Data [][2]*int `json:"data"`
		} `json:"series"`
	}

	require.NoError(t, json.Unmarshal([]byte(payload), &opt))
	require.Len(t, opt.Series, 1)
	require.Equal(t, line.Label, opt.Series[0].Name)

	for i, p := range line.Points {
		pair := opt.Series[0].Data[i]
		require.Equal(t, p.X, opt.Axis.Data[*pair[0]])

		if pair[1] == nil {
			require.Nil(t, p.Y)
		} else {
			require.Equal(t, p.Y, *pair[1])
		}
	}

	require.Equal(t, [][]any{{literal, 0}, {"Б", nil}, {"В", 5}}, data.Rows)
}

func TestVisualizationEmptyAndInvalid(t *testing.T) {
	data := table.Table{
		Columns: []table.Column{
			{Name: "x", Type: table.String},
			{Name: "y", Type: table.Number},
		},
	}
	for kind, want := range map[string]string{
		"table": `{"kind":"table","columns":["x","y"],"rows":[]}`,
		"line":  `{"kind":"line","label":"y","points":[]}`,
		"pie":   `{"kind":"pie","label":"y","points":[]}`,
	} {
		view, err := RenderVisualization(
			t.Context(),
			data,
			VisualizationOptions{Kind: kind, X: "x", Y: "y"},
			nil,
		)
		require.NoError(t, err)

		payload, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(t, want, string(payload))
	}

	for _, args := range [][3]string{{"line", "missing", "y"}, {"line", "x", "x"}, {"other", "", ""}} {
		_, err := RenderVisualization(
			t.Context(),
			data,
			VisualizationOptions{Kind: args[0], X: args[1], Y: args[2]},
			time.UTC,
		)
		require.Error(t, err)
	}
}

func TestVisualizationCharts(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "city", Type: table.String},
			{Name: "sales", Type: table.Integer},
			{Name: "plan", Type: table.Number},
		},
		Rows: [][]any{{"А", 0, 3.5}, {"Б", nil, 2.0}},
	}

	const (
		sales = `[{"x":"А","position":0,"y":0},{"x":"Б","position":1,"y":null}]`
		plan  = `[{"x":"А","position":0,"y":3.5},{"x":"Б","position":1,"y":2}]`
	)

	for _, kind := range []string{"pie", "doughnut", "bar", "area", "combo"} {
		opts := VisualizationOptions{Kind: kind, X: "city"}
		want := `{"kind":"` + kind + `","label":"sales","points":` + sales + `}`

		if kind == "pie" || kind == "doughnut" {
			opts.Y = "sales"
		} else {
			opts.Series = []layout.Series{{Field: "sales"}, {Field: "plan"}}

			a, b := kind, kind

			if kind == "combo" {
				a, b = "bar", "line"
				opts.Series[0].As, opts.Series[1].As = a, b
			}

			want = `{"kind":"` + kind + `","series":[
				{"label":"sales","as":"` + a + `","points":` + sales + `},
				{"label":"plan","as":"` + b + `","points":` + plan + `} ]}`
		}

		view, err := RenderVisualization(t.Context(), data, opts, time.UTC)
		require.NoError(t, err)

		payload, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(t, want, string(payload))

		for _, row := range opts.Series {
			require.Empty(t, row.Axis)
		}
	}
}

func TestVisualizationTimeAxis(t *testing.T) {
	stamp := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	data := table.Table{
		Columns: []table.Column{
			{Name: "day", Type: table.Date},
			{Name: "y", Type: table.Number},
		},
		Rows: [][]any{{nil, 1.0}, {stamp, 2.5}},
	}
	loc := time.FixedZone("MSK", 3*60*60)
	view, err := RenderVisualization(
		t.Context(),
		data,
		VisualizationOptions{Kind: "line", X: "day", Y: "y"},
		loc,
	)
	require.NoError(t, err)
	require.Equal(t, "MSK", view.TimeZone)
	require.True(t, view.DateOnly)
	require.Equal(t, 10800, view.TimeOffset)
	require.Equal(
		t,
		[]Point{{"02.01.2026", stamp.UnixMilli(), 2.5}},
		view.Points,
	)
}

func TestVisualizationIndicators(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{{Name: "y", Type: table.Integer}},
		Rows:    [][]any{{5}, {nil}, {0}, {nil}},
	}
	for kind, fields := range map[string]string{
		"stat":      "",
		"kpi":       `,"delta":-5`,
		"gauge":     `,"min":0,"max":100`,
		"bar_gauge": `,"min":-5,"max":0`,
		"sparkline": `,"values":[5,null,0,null]`,
	} {
		opts := VisualizationOptions{
			Kind:     kind,
			Y:        "y",
			Warning:  new(0.0),
			Critical: new(10.0),
		}
		switch kind {
		case "gauge":
			opts.Min, opts.Max = new(0.0), new(100.0)
		case "bar_gauge":
			opts.Min, opts.Max = new(-5.0), new(0.0)
		}

		view, err := RenderVisualization(t.Context(), data, opts, nil)
		require.NoError(t, err)

		payload, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(
			t,
			`{"kind":"`+kind+`","label":"y","value":0,"warning":0,"critical":10`+fields+`}`,
			string(payload),
		)

		for _, rows := range [][][]any{nil, {{nil}}} {
			empty := table.Table{Columns: data.Columns, Rows: rows}

			view, err = RenderVisualization(t.Context(), empty, opts, nil)
			require.NoError(t, err)

			payload, err = json.Marshal(view)
			require.NoError(t, err)
			require.Contains(t, string(payload), `"value":null`)
			require.NotContains(t, string(payload), `"delta"`)

			if kind == "sparkline" {
				require.Contains(t, string(payload), `"values":`)
				require.Equal(t, make([]any, len(rows)), view.Values)
			}
		}
	}
}

func TestVisualizationKPI(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{{Name: "y", Type: table.Number}},
		Rows:    [][]any{{0.2}, {nil}, {0.3}},
	}
	opts := VisualizationOptions{Kind: "kpi", Y: "y"}
	view, err := RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.InDelta(t, 0.1, view.Delta, 0)

	data.Rows = data.Rows[:2]
	view, err = RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Nil(t, view.Delta)
}

func TestVisualizationExactIntegers(t *testing.T) {
	t.Parallel()

	const safe int64 = 1<<53 - 1

	data := table.Table{
		Columns: []table.Column{{Name: "y", Type: table.Integer}},
		Rows: [][]any{
			{-safe},
			{safe},
			{nil},
			{-safe - 1},
			{safe + 1},
			{int64(math.MinInt64)},
			{int64(math.MaxInt64)},
		},
	}

	for kind, expected := range map[string]string{
		"kpi":       `"delta":"18446744073709551615"`,
		"sparkline": `"values":[-9007199254740991,9007199254740991,null,"-9007199254740992","9007199254740992","-9223372036854775808","9223372036854775807"]`,
	} {
		opts := VisualizationOptions{Kind: kind, Y: "y"}
		view, err := RenderVisualization(t.Context(), data, opts, nil)
		require.NoError(t, err)

		payload, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(
			t,
			`{"kind":"`+kind+`","label":"y","value":"9223372036854775807",`+expected+`}`,
			string(payload),
		)
	}

	data.Rows = [][]any{{safe + 2}, {safe + 1}}

	view, err := RenderVisualization(
		t.Context(),
		data,
		VisualizationOptions{Kind: "kpi", Y: "y"},
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, int64(-1), view.Delta)
}

func TestDistributionVisualization(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "group", Type: table.String},
			{Name: "x", Type: table.Integer},
			{Name: "y", Type: table.Number},
		},
		Rows: [][]any{
			{"А", 0, 2.0},
			{"Б", 1, 0.0},
			{"А", 0, 3.0},
			{"А", 10, -2.0},
			{"А", 10, nil},
		},
	}
	for _, tc := range []struct {
		opts VisualizationOptions
		want string
	}{
		{VisualizationOptions{Kind: "scatter", X: "x", Y: "y"}, `{"kind":"scatter","columns":["x","y"],"samples":[[0,2],[1,0],[0,3],[10,-2]]}`},
		{VisualizationOptions{Kind: "bubble", X: "x", Y: "x", Size: "y"}, `{"kind":"bubble","columns":["x","x","y"],"samples":[[0,0,2],[1,1,0],[0,0,3],[10,10,-2]]}`},
		{VisualizationOptions{Kind: "heatmap", X: "group", Y: "x", Value: "y"}, `{"kind":"heatmap","columns":["group","x","y"],"samples":[["А","0",5],["Б","1",0],["А","10",-2]]}`},
		{VisualizationOptions{Kind: "boxplot", X: "group", Y: "y"}, `{"kind":"boxplot","columns":["group","Минимум","Q1","Медиана","Q3","Максимум"],"samples":[["А",-2,0,2,2.5,3],["Б",0,0,0,0,0]]}`},
		{VisualizationOptions{Kind: "histogram", Y: "y", Bins: 5}, `{"kind":"histogram","columns":["От","До","Частота"],"samples":[[-2,-1,1],[-1,0,0],[0,1,1],[1,2,0],[2,3,2]]}`},
	} {
		view, err := RenderVisualization(t.Context(), data, tc.opts, nil)
		require.NoError(t, err)

		raw, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(raw))

		empty := data

		empty.Rows = data.Rows[4:]
		view, err = RenderVisualization(t.Context(), empty, tc.opts, nil)
		require.NoError(t, err)

		raw, err = json.Marshal(view)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"samples":[]`)
	}
}

func TestHistogramBoundaries(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		rows [][]any
		want string
	}{
		{[][]any{{-2.0}, {0.0}, {0.0}, {2.0}, {nil}}, `[[-2,0,1],[0,2,3]]`},
		{[][]any{{0.1}, {0.3}, {0.5}}, `[[0.1,0.3,1],[0.3,0.5,2]]`},
		{[][]any{{5.0}, {5.0}, {5.0}}, `[[5,5,3]]`},
	} {
		data := table.Table{
			Columns: []table.Column{{Name: "v", Type: table.Number}},
			Rows:    tc.rows,
		}
		view, err := RenderVisualization(
			t.Context(),
			data,
			VisualizationOptions{Kind: "histogram", Y: "v", Bins: 2},
			nil,
		)
		require.NoError(t, err)

		raw, err := json.Marshal(view.Samples)
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(raw))
	}
}

func TestDistributionErrors(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "s", Type: table.String},
			{Name: "v", Type: table.Number},
		},
		Rows: [][]any{{"DE", math.MaxFloat64}, {"DE", math.MaxFloat64}},
	}
	for _, opts := range []VisualizationOptions{
		{Kind: "scatter", X: "s", Y: "v"},
		{Kind: "map", X: "v", Y: "s", Value: "s"},
		{Kind: "geo_points", X: "v", Y: "v", Value: "s"},
		{Kind: "geo_regions", X: "s", Value: "v"},
		{Kind: "geo_regions", X: "v", Value: "v"},
		{Kind: "bubble", X: "v", Y: "v", Size: "missing"},
		{Kind: "histogram", Y: "v", Bins: 0},
		{Kind: "heatmap", X: "s", Y: "s", Value: "v"},
	} {
		_, err := RenderVisualization(t.Context(), data, opts, nil)
		require.Error(t, err)
	}
}

func TestDistributionPrecision(t *testing.T) {
	t.Parallel()

	const first = int64(9007199254740992)

	data := table.Table{
		Columns: []table.Column{
			{Name: "x", Type: table.Number},
			{Name: "v", Type: table.Integer},
		},
		Rows: [][]any{{math.Copysign(0, -1), first}, {0.0, first + 1}},
	}

	for _, tc := range []struct {
		opts VisualizationOptions
		want string
	}{
		{VisualizationOptions{Kind: "histogram", Y: "v", Bins: 2}, `[["9007199254740992","9007199254740992.5",1],["9007199254740992.5","9007199254740993",1]]`},
		{VisualizationOptions{Kind: "heatmap", X: "x", Y: "x", Value: "v"}, `[["0","0","18014398509481985"]]`},
		{VisualizationOptions{Kind: "boxplot", X: "x", Y: "v"}, `[["0","9007199254740992","9007199254740992.25","9007199254740992.5","9007199254740992.75","9007199254740993"]]`},
	} {
		view, err := RenderVisualization(t.Context(), data, tc.opts, nil)
		require.NoError(t, err)

		raw, err := json.Marshal(view.Samples)
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(raw))
	}
}

func TestWeightedVisualization(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "from", Type: table.String},
			{Name: "to", Type: table.String},
			{Name: "weight", Type: table.Number},
		},
		Rows: [][]any{
			{"A", "B", 0.1},
			{"C", "B", 4.0},
			{"B", "D", 4.3},
			{"A", "B", 0.2},
			{"D", "E", 0.0},
			{nil, "B", 1.0},
			{"A", nil, 1.0},
			{"A", "B", nil},
		},
	}
	for _, kind := range []string{"treemap", "sankey"} {
		opts := VisualizationOptions{
			Kind:  kind,
			X:     "from",
			Y:     "to",
			Value: "weight",
		}
		view, err := RenderVisualization(t.Context(), data, opts, nil)
		require.NoError(t, err)
		require.Equal(t, []string{"from", "to", "weight"}, view.Columns)
		require.Equal(t, [][]any{
			{"A", "B", 0.3}, {"C", "B", 4.0}, {"B", "D", 4.3}, {"D", "E", 0.0},
		}, view.Samples)

		other := data

		other.Rows = data.Rows[5:]
		view, err = RenderVisualization(t.Context(), other, opts, nil)
		require.NoError(t, err)
		require.Equal(t, [][]any{}, view.Samples)

		other.Rows = [][]any{{"A", "B", 5.0}, {"A", "B", -1.0}}
		_, err = RenderVisualization(t.Context(), other, opts, nil)
		require.Error(t, err)
	}

	for _, edge := range [][]any{{"B", "B", 1.0}, {"D", "A", 1.0}} {
		cyclic := data

		cyclic.Rows = append(cyclic.Rows, edge)

		_, err := RenderVisualization(t.Context(), cyclic, VisualizationOptions{
			Kind: "sankey", X: "from", Y: "to", Value: "weight",
		}, nil)
		require.ErrorContains(t, err, "цикл")
	}
}

func TestWaterfallVisualization(t *testing.T) {
	t.Parallel()

	opts := VisualizationOptions{Kind: "waterfall", X: "stage", Y: "change"}
	data := table.Table{
		Columns: []table.Column{
			{Name: "stage", Type: table.String},
			{Name: "change", Type: table.Integer},
		},
		Rows: [][]any{
			{"B", nil},
			{nil, 2},
			{"A", 3},
			{"B", -8},
			{"A", 2},
			{"C", 1},
			{"D", 0},
			{"E", int64(9007199254740995)},
		},
	}
	view, err := RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(
		t,
		[]string{"stage", "change", "Накопленная сумма"},
		view.Columns,
	)
	require.Equal(t, [][]any{
		{"A", 5.0, 5.0},
		{"B", -8.0, -3.0},
		{"C", 1.0, -2.0},
		{"D", 0.0, -2.0},
		{"E", "9007199254740995", "9007199254740993"},
	}, view.Samples)

	data.Rows = data.Rows[:2]
	view, err = RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, [][]any{}, view.Samples)

	data.Columns[1].Type = table.Number
	data.Rows = [][]any{{"A", math.MaxFloat64}, {"B", math.MaxFloat64}}
	_, err = RenderVisualization(t.Context(), data, opts, nil)
	require.Error(t, err)
}

func TestPivotVisualization(t *testing.T) {
	opts := VisualizationOptions{
		Kind:  "pivot",
		X:     "team",
		Y:     "month",
		Value: "amount",
	}
	data := table.Table{
		Columns: []table.Column{
			{Name: "team", Type: table.String},
			{Name: "month", Type: table.String},
			{Name: "amount", Type: table.Integer},
		},
		Rows: [][]any{{nil, "март", 4}, {"A", nil, 3}, {"C", "март", nil}},
	}
	view, err := RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)
	require.Equal(t, []string{"team", "Итого"}, view.Columns)
	require.Equal(t, [][]string{}, view.Rows)

	data.Rows = append(
		data.Rows,
		[]any{"B", "янв", 2},
		[]any{"B", "янв", 3},
		[]any{"B", "фев", -1},
		[]any{
			"A",
			"фев",
			4,
		},
		[]any{"D", "янв", 1},
		[]any{"D", "янв", -1},
		[]any{"D", "янв", nil},
	)
	view, err = RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)
	require.Equal(t, "pivot", view.Kind)
	require.Equal(t, []string{"team", "янв", "фев", "Итого"}, view.Columns)
	require.Equal(
		t,
		[][]string{
			{"B", "5", "-1", "4"},
			{"A", "—", "4", "4"},
			{"D", "0", "—", "0"},
			{"Итого", "5", "3", "8"},
		},
		view.Rows,
	)

	data.Rows = [][]any{{"A", "x", int64(1 << 53)}, {"A", "x", 1}}
	view, err = RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", view.Rows[1][2])

	data.Columns[2].Type = table.Number
	data.Rows = [][]any{{"A", "x", 0.1}, {"A", "x", 0.2}, {"A", "y", -0.3}}
	view, err = RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)
	require.Equal(t, []string{"Итого", "0,3", "-0,3", "0"}, view.Rows[1])
}

func TestPivotCellLimit(t *testing.T) {
	data := table.Table{
		Columns: []table.Column{
			{Name: "x", Type: table.Integer},
			{Name: "y", Type: table.Integer},
		},
	}
	opts := VisualizationOptions{Kind: "pivot", X: "x", Y: "y", Value: "x"}

	for i := range 5001 {
		data.Rows = append(data.Rows, []any{i % 100, i % 50})
	}

	view, err := RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)
	require.Len(t, view.Rows, 101)
	require.Len(t, view.Columns, 52)

	data.Rows = append(data.Rows, []any{100, 0})
	_, err = RenderVisualization(t.Context(), data, opts, time.UTC)
	require.Error(t, err)
}

func TestConditionalTableVisualization(t *testing.T) {
	data := table.Table{
		Columns: []table.Column{{Name: "v", Type: table.Number}},
		Rows:    [][]any{{-1.0}, {0.0}, {9.9999}, {10.0}, {nil}},
	}
	opts := VisualizationOptions{
		Kind:     "conditional_table",
		Y:        "v",
		Warning:  new(0.0),
		Critical: new(10.0),
	}
	view, err := RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)

	plain, err := RenderVisualization(
		t.Context(),
		data,
		VisualizationOptions{},
		time.UTC,
	)
	require.NoError(t, err)
	require.Equal(t, plain.Rows, view.Rows)
	require.Equal(t, plain.Columns, view.Columns)
	require.Equal(
		t,
		[]string{"normal", "warning", "warning", "critical", "missing"},
		view.Statuses,
	)

	opts.Warning = nil
	data.Rows = nil
	view, err = RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)

	body, err := json.Marshal(view)
	require.NoError(t, err)
	require.JSONEq(
		t,
		`{"kind":"conditional_table","column":0,"columns":["v"],"rows":[],"statuses":[],"critical":10}`,
		string(body),
	)

	for range 1001 {
		data.Rows = append(data.Rows, []any{10.0})
	}

	view, err = RenderVisualization(t.Context(), data, opts, time.UTC)
	require.NoError(t, err)
	require.Len(t, view.Statuses, 1000)
	require.Equal(t, "critical", view.Statuses[999])
	require.NotEmpty(t, view.LimitNote)
}

func TestGeoVisualization(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "lon", Type: table.Number},
			{Name: "lat", Type: table.Integer},
			{Name: "place", Type: table.String},
			{Name: "count", Type: table.Integer},
		},
		Rows: [][]any{
			{0.0, 0, "A", 0},
			{nil, 45, "B", 1},
			{181.0, 50, "C", 2},
			{0.0, 0, "D", 10},
			{12.0, nil, "E", 3},
			{37.0, 55, "F", 4},
			{-180.0, -90, "G", 5},
			{180.0, 90, "H", 6},
			{-180.1, 0, "I", 7},
			{1.0, 91, "J", 8},
			{1.0, -91, "K", 9},
			{2.0, 2, nil, nil},
		},
	}

	for _, tc := range []struct{ kind, value, want string }{
		{"map", "place", `[[0,0,"A"],[0,0,"D"],[37,55,"F"],[-180,-90,"G"],[180,90,"H"]]`},
		{"geo_points", "count", `[[0,0,0],[0,0,10],[37,55,4],[-180,-90,5],[180,90,6]]`},
	} {
		opts := VisualizationOptions{
			Kind:  tc.kind,
			X:     "lon",
			Y:     "lat",
			Value: tc.value,
		}
		view, err := RenderVisualization(t.Context(), data, opts, nil)
		require.NoError(t, err)
		require.Equal(t, []string{"lon", "lat", tc.value}, view.Columns)

		raw, err := json.Marshal(view.Samples)
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(raw))

		invalid := data

		invalid.Rows = data.Rows[8:]
		view, err = RenderVisualization(t.Context(), invalid, opts, nil)
		require.NoError(t, err)
		require.Equal(t, [][]any{}, view.Samples)
	}
}

func TestGeoRegions(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "code", Type: table.String},
			{Name: "n", Type: table.Integer},
		},
		Rows: [][]any{
			{" de ", 3},
			{"DE", -3},
			{"FR", 5},
			{"ZZ", 100},
			{"SOL", 1},
			{nil, 2},
			{"US", nil},
			{"ru", int64(9007199254740992)},
			{"RU", 1},
		},
	}
	opts := VisualizationOptions{Kind: "geo_regions", X: "code", Value: "n"}
	view, err := RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"code", "n"}, view.Columns)

	raw, err := json.Marshal(view.Samples)
	require.NoError(t, err)
	require.JSONEq(
		t,
		`[["DE",0],["FR",5],["RU","9007199254740993"]]`,
		string(raw),
	)

	data.Rows = data.Rows[3:7]
	view, err = RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, [][]any{}, view.Samples)

	data.Rows = make([][]any, 5001)
	_, err = RenderVisualization(t.Context(), data, opts, nil)

	var failure document.BlockError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, document.ChartTooLarge, failure.Code)
}

func TestVisualizationSpecialized(t *testing.T) {
	t.Parallel()

	msg := "<img>\n" + strings.Repeat("x", 4096)
	data := table.Table{
		Columns: []table.Column{
			{Name: "message", Type: table.String},
			{Name: "level", Type: table.String},
			{Name: "time", Type: table.String},
		},
		Rows: [][]any{{msg, "WARN", "12:00"}, {"Готово", "INFO", "12:00"}},
	}
	opts := VisualizationOptions{
		Kind:  "logs",
		X:     "time",
		Y:     "level",
		Value: "message",
	}
	view, err := RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, "logs", view.Kind)
	require.Equal(t, []string{"time", "level", "message"}, view.Columns)
	require.Equal(
		t,
		[][]string{{"12:00", "WARN", msg}, {"12:00", "INFO", "Готово"}},
		view.Rows,
	)

	for _, kind := range []string{"events", "service_status"} {
		pair := VisualizationOptions{Kind: kind, X: "time", Value: "message"}

		view, err = RenderVisualization(t.Context(), data, pair, nil)
		require.NoError(t, err)
		require.Equal(t, kind, view.Kind)
		require.Equal(t, []string{"time", "message"}, view.Columns)
		require.Equal(
			t,
			[][]string{{"12:00", msg}, {"12:00", "Готово"}},
			view.Rows,
		)
	}

	data.Rows = nil
	view, err = RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, [][]string{}, view.Rows)

	opts.Value = "missing"
	_, err = RenderVisualization(t.Context(), data, opts, nil)
	require.Error(t, err)
}

func TestVisualizationLogPrecision(t *testing.T) {
	t.Parallel()

	data := table.Table{
		Columns: []table.Column{
			{Name: "time", Type: table.DateTime},
			{Name: "id", Type: table.Integer},
		},
		Rows: [][]any{{time.Unix(42, 123).UTC(), int64(9007199254740993)}},
	}
	opts := VisualizationOptions{Kind: "logs", X: "time", Y: "id", Value: "id"}
	view, err := RenderVisualization(
		t.Context(),
		data,
		opts,
		time.FixedZone("MSK", 3*3600),
	)
	require.NoError(t, err)
	require.Equal(t, "1970-01-01T03:00:42.000000123+03:00", view.Rows[0][0])
	require.Equal(t, "9007199254740993", view.Rows[0][1])
	require.Equal(t, "9007199254740993", view.Rows[0][2])

	data.Columns[0].Type = table.Date
	data.Rows[0][0] = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	opts = VisualizationOptions{Kind: "events", X: "time", Value: "id"}
	view, err = RenderVisualization(
		t.Context(),
		data,
		opts,
		time.FixedZone("EST", -5*3600),
	)
	require.NoError(t, err)
	require.Equal(t, "2026-01-01", view.Rows[0][0])
}

func TestVisualizationJSON(t *testing.T) {
	t.Parallel()

	deep := strings.Repeat("[", 1000) + strings.Repeat("]", 1000)
	values := strings.Repeat("0,", 1024) + "0"
	wide := strings.Repeat("[", 12) + values + strings.Repeat("]", 12)

	const (
		invalid = `{"bad":<img>`
		valid   = `{"ids":[9007199254740993,0,false,null]}`
	)

	data := table.Table{
		Columns: []table.Column{{Name: "payload", Type: table.String}},
		Rows:    [][]any{{invalid}, {valid}, {deep}, {wide}},
	}
	opts := VisualizationOptions{Kind: "json", Value: "payload"}
	view, err := RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, "json", view.Kind)
	require.Equal(t, []string{"payload"}, view.Columns)
	require.Equal(t, [][]string{{invalid}, {`{
  "ids": [
    9007199254740993,
    0,
    false,
    null
  ]
}`}, {deep}, {wide}}, view.Rows)

	data.Columns[0].Type = table.Integer
	data.Rows = [][]any{{int64(9007199254740993)}}
	view, err = RenderVisualization(t.Context(), data, opts, nil)
	require.NoError(t, err)
	require.Equal(t, [][]string{{"9007199254740993"}}, view.Rows)
}
