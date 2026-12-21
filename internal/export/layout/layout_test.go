package layout

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCleanFileName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		fallback string
		want     string
	}{
		{"unix path and line breaks", "../x\r\ny", "отчёт", "xy"},
		{"windows path", `C:\folder\Отчёт за год`, "отчёт", "Отчёт за год"},
		{"windows drive relative", `C:Отчёт`, "отчёт", "Отчёт"},
		{"control characters", "a\x00b\x7fc", "отчёт", "abc"},
		{"double dots", "a...b..c", "отчёт", "a.bc"},
		{"empty", "", "отчёт", "отчёт"},
		{"dot only", "...", "отчёт", "отчёт"},
		{"fallback cleanup", " \r\n ", "../резерв\r\n", "резерв"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, CleanFileName(tt.input, tt.fallback))
		})
	}
}

func TestLayoutBlockJSON(t *testing.T) {
	t.Parallel()

	const input = `{
		"title": "Продажи",
		"formats": ["html", "xlsx"],
		"layout": {
			"page": {"orientation": "portrait"},
			"tabs": [{"id": "sales", "title": "Продажи", "rows": [
				{"blocks": [
					{"id": "details", "type": "table", "w": 6, "table": "data",
					 "columns": [{"field": "amount", "format": "money", "decimals": 0}],
					 "on_click": {"action": "open_report", "report": "details", "params": {}}},
					{"id": "trend", "type": "chart", "w": 6, "table": "data",
					 "kind": "line", "x": "day", "series": [{"field": "amount"}]},
					{"id": "total", "type": "metric", "w": 6, "table": "total",
					 "field": "amount", "label": "Всего", "format": "money"},
					{"id": "help", "type": "text", "w": 6, "text": "Описание"}
				]},
				{"blocks": [{"id": "section", "type": "heading", "w": 12, "text": "Сводка"}]},
				{"blocks": [{"id": "line", "type": "divider", "w": 12}]}
			]}]
		}
	}`

	var report Report

	require.NoError(t, json.Unmarshal([]byte(input), &report))

	blocks := report.Layout.Tabs[0].Rows[0].Blocks
	require.Equal(t, "amount", blocks[0].Columns[0].Field)
	require.Equal(t, "day", blocks[1].X)
	require.Equal(t, "Всего", blocks[2].Label)

	data, err := json.Marshal(report)
	require.NoError(t, err)
	require.JSONEq(t, input, string(data))
}

func TestBlockHeight(t *testing.T) {
	t.Parallel()

	for _, fields := range []string{
		`"type":"table","table":"data"`,
		`"type":"text","text":"Описание"`,
		`"type":"metric","table":"data","field":"x"`,
		`"type":"heading","text":"Заголовок"`,
		`"type":"divider"`,
		`"type":"chart","height":"s","table":"data","kind":"line","x":"x","series":[{"field":"y"}]`,
	} {
		report := func(height string) []byte {
			return []byte(
				`{"title":"X","formats":["html"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"a","w":6,` + fields + `,"height_px":` + height + `}]}]}}`,
			)
		}
		minHeight, tooSmall := "24", "23"

		if strings.Contains(fields, `"chart"`) {
			minHeight, tooSmall = "160", "159"
		}

		for _, valid := range []string{minHeight, "480"} {
			require.NoError(t, ValidateJSON(report(valid)))
		}

		for _, invalid := range []string{tooSmall, "481", "201.5", "null", `"320"`} {
			require.ErrorContains(
				t,
				ValidateJSON(report(invalid)),
				"/layout/rows/0/blocks/0/height_px",
			)
		}
	}
}
