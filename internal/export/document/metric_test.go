package document

import (
	"context"
	"testing"
	"time"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestMetricDelta(t *testing.T) {
	for _, test := range []struct {
		name     string
		value    int
		compare  int
		good     string
		absolute int64
		delta    string
		percent  string
		color    string
	}{
		{"increase good", 120, 100, "up", 20, "+20", "+20 %", "#136732"},
		{"decrease good", 80, 100, "down", -20, "-20", "-20 %", "#136732"},
		{"increase bad", 120, 100, "down", 20, "+20", "+20 %", "#B42318"},
		{"zero basis", 20, 0, "up", 20, "+20", "", "#136732"},
		{"negative basis", -80, -100, "", 20, "+20", "+20 %", ""},
		{"no change", 100, 100, "up", 0, "0", "0 %", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := table.Table{
				Columns: []table.Column{
					{
						Name: "value",
						Type: table.Integer,
					},
					{Name: "base", Type: table.Integer},
				},
				Rows: [][]any{{test.value, test.compare}},
			}
			doc, err := metricDoc(
				t.Context(),
				source,
				nil,
				layout.MetricOptions{
					Field: "value", Compare: "base", Good: test.good,
				},
			)
			require.NoError(t, err)

			view := doc.Tabs[0].Rows[0].Blocks[0].Metric
			require.Equal(t, "Сумма", view.Label)
			require.Equal(t, test.value, view.Value.Raw)
			require.Equal(t, "#,##0", view.Value.NumFmt)
			require.Equal(t, test.absolute, view.Delta.Absolute.Raw)
			require.Equal(t, test.delta, view.Delta.Absolute.Text)
			require.Equal(t, test.color, view.Delta.Color)

			if test.percent == "" {
				require.Nil(t, view.Delta.Relative)
			} else {
				require.Equal(t, test.percent, view.Delta.Relative.Text)

				basis := float64(test.compare)
				if basis < 0 {
					basis = -basis
				}

				require.InDelta(
					t,
					float64(test.absolute)/basis,
					view.Delta.Relative.Raw,
					1e-12,
				)
			}

			if test.absolute > 0 {
				require.Equal(t, `"+"#,##0`, view.Delta.Absolute.NumFmt)

				if view.Delta.Relative != nil {
					require.Equal(t, `"+"#,##0" "%`, view.Delta.Relative.NumFmt)
				}
			}
		})
	}
}

func TestMetricSparkFromAnotherTable(t *testing.T) {
	at := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	source := table.Table{
		Columns: []table.Column{{Name: "value", Type: table.Number}},
		Rows:    [][]any{{nil}},
	}

	for _, test := range []struct {
		name  string
		xType table.Type
		x     any
	}{
		{"time", table.DateTime, at},
		{"category", table.String, "Декабрь"},
	} {
		t.Run(test.name, func(t *testing.T) {
			series := table.Table{
				Columns: []table.Column{
					{
						Name: "x",
						Type: test.xType,
					},
					{Name: "y", Type: table.Number},
				},
				Rows: [][]any{{test.x, 25.0}, {nil, nil}},
			}
			doc, err := metricDoc(
				t.Context(),
				source,
				map[string]table.Table{"series": series},
				layout.MetricOptions{
					Field: "value",
					Spark: &layout.Spark{Table: "series", X: "x", Y: "y"},
				},
			)
			require.NoError(t, err)

			view := doc.Tabs[0].Rows[0].Blocks[0].Metric
			require.Nil(t, view.Value.Raw)
			require.Empty(t, view.Value.Text)
			require.Nil(t, view.Delta)
			require.Equal(t, &SparkView{
				XType: test.xType, YType: table.Number,
				Points: []SparkPoint{{X: test.x, Y: 25.0}, {}},
			}, view.Spark)
		})
	}
}

func TestMetricBlockError(t *testing.T) {
	for name, test := range map[string]struct {
		rows    [][]any
		options layout.MetricOptions
	}{
		"no rows":       {nil, layout.MetricOptions{Field: "value"}},
		"two rows":      {[][]any{{12, nil, ""}, {13, nil, ""}}, layout.MetricOptions{Field: "value"}},
		"missing field": {[][]any{{12, nil, ""}}, layout.MetricOptions{Field: "private-name"}},
		"bad compare":   {[][]any{{12, nil, "private-value"}}, layout.MetricOptions{Field: "value", Compare: "text"}},
		"nil compare":   {[][]any{{12, nil, ""}}, layout.MetricOptions{Field: "value", Compare: "base"}},
		"missing spark": {[][]any{{12, nil, ""}}, layout.MetricOptions{Field: "value", Spark: &layout.Spark{Table: "private-series"}}},
		"same spark":    {[][]any{{12, nil, ""}}, layout.MetricOptions{Field: "value", Spark: &layout.Spark{Table: "data", X: "value", Y: "base"}}},
		"bad spark y":   {[][]any{{12, nil, ""}}, layout.MetricOptions{Field: "value", Spark: &layout.Spark{Table: "series", X: "x", Y: "y"}}},
	} {
		t.Run(name, func(t *testing.T) {
			source := table.Table{
				Columns: []table.Column{
					{Name: "value", Type: table.Integer},
					{Name: "base", Type: table.Integer},
					{Name: "text", Type: table.String},
				},
				Rows: test.rows,
			}
			tables := map[string]table.Table{"series": {
				Columns: []table.Column{
					{Name: "x", Type: table.String},
					{Name: "y", Type: table.String},
				},
				Rows: [][]any{{"x", "private-value"}},
			}}
			doc, err := metricDoc(t.Context(), source, tables, test.options)
			require.Nil(t, doc)

			var failure BlockError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, RenderFailed, failure.Code)
			require.Equal(
				t,
				"/nodes/2/properties/layout/rows/0/blocks/0",
				failure.Path,
			)
			require.NotContains(t, failure.Message, "private")
		})
	}
}

func metricDoc(
	ctx context.Context,
	source table.Table,
	input map[string]table.Table,
	options layout.MetricOptions,
) (*Doc, error) {
	if input == nil {
		input = make(map[string]table.Table)
	}

	input["data"] = source

	l := layout.Layout{Rows: []layout.Row{{Blocks: []layout.Block{
		{
			Type:          layout.BlockTypeMetric,
			Label:         "Сумма",
			Table:         "data",
			MetricOptions: options,
		},
	}}}}

	return Resolve(ctx, input, l, PageContext{NodeIndex: 2})
}
