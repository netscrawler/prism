package html

import (
	"bytes"
	"encoding/json/v2"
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

	grid, err := RenderVisualization(t.Context(), data, "", "", "", nil)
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
		"line",
		"team",
		"count",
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
	} {
		view, err := RenderVisualization(t.Context(), data, kind, "x", "y", nil)
		require.NoError(t, err)

		payload, err := json.Marshal(view)
		require.NoError(t, err)
		require.JSONEq(t, want, string(payload))
	}

	for _, args := range [][3]string{{"line", "missing", "y"}, {"line", "x", "x"}, {"other", "", ""}} {
		_, err := RenderVisualization(
			t.Context(),
			data,
			args[0],
			args[1],
			args[2],
			time.UTC,
		)
		require.Error(t, err)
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
	view, err := RenderVisualization(t.Context(), data, "line", "day", "y", loc)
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
