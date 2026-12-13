//go:build chromium

package format

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"support_bot/assets"
	"support_bot/internal/export/browser"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestChartFormatterEquivalence(t *testing.T) {
	t.Parallel()

	cases := append(excelNumberCases(), excelOtherCases()...)

	cases = slices.AppendSeq(cases, maps.Values(excelReferenceCases()))

	pool, err := browser.NewPool(os.Getenv("EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	var actual []string

	require.NoError(t, pool.RunHTML(ctx, chartFormatterHTML(t, cases),
		chromedp.Evaluate(`(() => {
    const canvas = document.querySelector('[data-chart-canvas]');
    const chart = echarts.getInstanceByDom(canvas);
    const values = JSON.parse(document.querySelector('#values').textContent);
    return chart.getOption().series[0].tooltip.valueFormatter(values);
})()`, &actual),
	))
	require.Len(t, actual, len(cases))

	for i, test := range cases {
		require.Equal(t, FormatValue(test.value, test.spec, nil), actual[i],
			"code %s, value %v", ExcelNumFmt(test.spec), test.value)
	}
}

func chartFormatterHTML(t *testing.T, cases []formatCase) []byte {
	t.Helper()

	formats := make([]map[string]string, len(cases))
	values := make([]any, len(cases))

	for i, test := range cases {
		formats[i] = map[string]string{"code": ExcelNumFmt(test.spec)}
		if test.spec.NullText != nil {
			formats[i]["null_text"] = *test.spec.NullText
		}

		values[i] = test.value
		switch value := test.value.(type) {
		case time.Time:
			values[i] = value.UnixMilli()
		case time.Duration:
			values[i] = value.Nanoseconds()
		}
	}

	formatJSON, err := json.Marshal(formats)
	require.NoError(t, err)

	valueJSON, err := json.Marshal(values)
	require.NoError(t, err)

	return fmt.Appendf(nil, `<!doctype html><meta charset="utf-8"><body>
<div data-chart><div data-chart-canvas style="width:450px;height:300px"></div>
<script type="application/json">
{"fmt":{"time_zone":"Europe/Moscow"},
 "xAxis":{"type":"category","data":["E04"]},"yAxis":{"type":"value"},
 "series":[{"type":"bar","data":[1],"fmt":%s}]}
</script></div>
<script type="application/json" id="values">%s</script>
<script>%s</script><script>%s</script>`, formatJSON, valueJSON, assets.ECharts, assets.ChartInit)
}
