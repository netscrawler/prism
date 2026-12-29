package html

import (
	"bytes"
	"encoding/json/v2"
	"math"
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
