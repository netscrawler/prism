//go:build chromium

package html

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	static "prism/assets"
	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/pkg/httplib"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDashboardSandbox проверяет запуск графиков и ограничения CSP в iframe ЛК.
func TestDashboardSandbox(t *testing.T) {
	const observer = `
		window.addEventListener("load", () => {
			function clickAt(canvas, [x, y]) {
				canvas.scrollIntoView();
				const bounds = canvas.getBoundingClientRect();
				const clientX = bounds.left + x;
				const clientY = bounds.top + y;
				const target = document.elementFromPoint(clientX, clientY);
				if (!target) throw new Error("no SVG target at the selected point");

				for (const type of ['mousedown', 'mouseup', 'click']) {
					target.dispatchEvent(new MouseEvent(type, { bubbles: true, clientX, clientY }));
				}
			}

			function collect() {
				if (document.body.dataset.chartsReady !== "1") {
					requestAnimationFrame(collect);
					return;
				}

				let probeError;
				const table = document.querySelector('.report-table');
				const height = table.offsetHeight;
				try {
					document.querySelector('[data-block-id="rows"] tr[data-row-index="2"] td').click();

					const canvas = document.querySelector('[data-block-id="bubble"] [data-chart-canvas]');
					const chart = echarts.getInstanceByDom(canvas);
					const series = chart.getOption().series;
					const seriesIndex = series.findIndex(({ row_indices }) => row_indices[0] === 2);
					clickAt(canvas, chart.convertToPixel({ seriesIndex }, series[seriesIndex].data[0].slice(0, 2)));

					const radarCanvas = document.querySelector('[data-block-id="radar"] [data-chart-canvas]');
					const radar = echarts.getInstanceByDom(radarCanvas).getModel().getSeriesByIndex(0);
					clickAt(radarCanvas, radar.coordinateSystem.dataToPoint(radar.option.data[0].value[2], 2));

					if (parent !== window) {
						const row = table.querySelector('[data-row-index="2"] button');
						if (!row || !table.querySelector('th[scope="col"]') ||
							table.querySelectorAll('th[scope="rowgroup"]').length !== 2 ||
							table.querySelectorAll('button').length !== 3) throw Error('grouped row action');
						const details = canvas.parentElement.querySelector('details');
						details.open = true;
						details.dispatchEvent(new Event('toggle'));
						const point = details.querySelector('[data-row-index="2"] button');
						if (!point.textContent.includes('Юг')) throw Error('split series label');
						row.addEventListener('click', () => details.querySelector('[data-row-index="2"] button').focus());
						row.focus();
					}
				} catch (error) {
					probeError = String(error);
				}

				parent.postMessage({
					height,
					charts: document.querySelectorAll("[data-chart-canvas] svg:has(path)").length,
					controlScriptRan: window.controlScriptRan === true,
					probeError,
				}, "*");
			}
			collect();
		});
	`

	doc := resolveCharts(t, "bubble", "radar")
	doc.Tabs[0].Rows = append(doc.Tabs[0].Rows, document.Row{Blocks: []document.Block{{
		ID: "rows", Width: 12, Click: &document.ClickBlock{Action: layout.OnClick{Action: "url"}},
		Table: &document.TableView{
			Columns: []layout.Column{{Title: "Порядок"}},
			Groups: []document.Group{
				{Title: "А", TotalLabel: "Итого по 2 строкам", Cells: [][]document.Cell{{{Text: "Первый"}}, {{Text: "Второй"}}}, Totals: map[string]document.Cell{"n": {Text: "2"}}},
				{Title: "Б", Cells: [][]document.Cell{{{Text: "Третий"}}}},
			},
			AllCells:  [][]document.Cell{{{Text: "Скрытое поле"}}},
			Clickable: true,
		},
	}}})

	for _, row := range doc.Tabs[0].Rows {
		for _, block := range row.Blocks {
			if block.ID == "pie" {
				block.Chart.Series[0].Title = "Север"
			}
			if block.ID == "treemap" || block.ID == "pie" {
				block.Chart.Legend = "top"
			}
		}
	}
	doc.Tabs[0].Title = "Данные"
	doc.Tabs = append(doc.Tabs, document.Tab{Title: "Обзор"})
	rendered, err := Render(doc)
	require.NoError(t, err)

	require.NotContains(t, string(rendered.HTML), "Скрытое поле")

	var externalRequests atomic.Int64

	external := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			externalRequests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}),
	)
	defer external.Close()

	probes := fmt.Sprintf(`<img src="%s/probe" alt="">
		<script>window.controlScriptRan = true;</script><script>%s</script>`, external.URL, observer)
	end := bytes.LastIndex(rendered.HTML, []byte("</body>"))
	require.GreaterOrEqual(t, end, 0)

	html := bytes.Join(
		[][]byte{rendered.HTML[:end], []byte(probes), rendered.HTML[end:]},
		nil,
	)
	hash := sha256.Sum256([]byte(observer))

	rendered.ScriptHashes = append(
		rendered.ScriptHashes,
		"sha256-"+base64.StdEncoding.EncodeToString(hash[:]),
	)

	embeddedClickTag := []byte("<script>" + static.DashboardClicks + "</script>")
	require.Contains(t, string(html), string(embeddedClickTag))
	require.Contains(t, rendered.ScriptHashes, clickScript.hash)

	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, httplib.WriteDashboard(w, bytes.NewReader(html), rendered.ScriptHashes))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httplib.ContentType, "text/html")

		_, err := fmt.Fprintf(w, `<!doctype html>
			<script>
				window.clicks = [];
				addEventListener("message", (event) => {
					if (event.source === document.querySelector("iframe").contentWindow) {
						if (event.data.type === "on_click") {
							clicks.push(event.data);
						} else {
							window.result = { ...event.data, clicks, origin: event.origin };
						}
					}
				});
			</script>
			<iframe src="/version" sandbox="allow-scripts" width="1200" height="900"></iframe>`)
		assert.NoError(t, err)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	options := []chromedp.ExecAllocatorOption{
		chromedp.Headless,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.DisableGPU,
		chromedp.Flag("no-sandbox", false),
	}
	if path := os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"); path != "" {
		options = append(options, chromedp.ExecPath(path))
	}

	deadline, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()

	allocator, closeAllocator := chromedp.NewExecAllocator(deadline, options...)
	defer closeAllocator()

	browser, closeBrowser := chromedp.NewContext(allocator)
	defer closeBrowser()

	var result struct {
		Height           int              `json:"height"`
		Charts           int              `json:"charts"`
		ControlScriptRan bool             `json:"controlScriptRan"`
		Origin           string           `json:"origin"`
		ProbeError       string           `json:"probeError"`
		Clicks           []map[string]any `json:"clicks"`
	}

	require.NoError(t, chromedp.Run(browser,
		chromedp.Navigate(server.URL),
		chromedp.Poll("window.result", &result),
	))
	require.Equal(t, len(chartBuilders), result.Charts)
	require.False(t, result.ControlScriptRan)
	require.Equal(t, 218, result.Height)
	require.Empty(t, result.ProbeError)
	require.Equal(t, "null", result.Origin)
	require.Equal(t, []map[string]any{
		{"type": "on_click", "block_id": "rows", "row_index": float64(2)},
		{"type": "on_click", "block_id": "bubble", "row_index": float64(2)},
		{"type": "on_click", "block_id": "radar", "row_index": float64(2)},
	}, result.Clicks)
	var clicks []map[string]any
	require.NoError(t, chromedp.Run(browser,
		chromedp.KeyEvent(kb.Enter), chromedp.KeyEvent(" "),
		chromedp.Poll("window.clicks.length >= 5 && window.clicks", &clicks),
	))
	require.Equal(t, append(result.Clicks, result.Clicks[:2]...), clicks)

	var standalone, focus, selected, printed bool
	var values []string
	require.NoError(t, chromedp.Run(browser, chromedp.Navigate(server.URL+"/version"),
		chromedp.Poll("document.body.dataset.chartsReady === '1'", nil),
		chromedp.Evaluate(`Array.from(document.querySelectorAll('details'), details => {
					details.open = true;
					details.dispatchEvent(new Event('toggle'));
					return details.querySelector('tbody').textContent;
			})`, &values),
		chromedp.Evaluate("!document.querySelector('tr button')", &standalone),
		chromedp.Focus("#report-tab-0", chromedp.ByQuery),
		chromedp.KeyEvent(kb.ArrowRight),
		chromedp.Evaluate(`document.activeElement.checked && document.activeElement.id === 'report-tab-1' &&
			getComputedStyle(document.activeElement.nextElementSibling).outlineWidth === '2px'`, &focus),
		chromedp.KeyEvent(kb.ArrowLeft),
		chromedp.Focus(`[data-block-id="pie"] [aria-pressed]`, chromedp.ByQuery),
		chromedp.KeyEvent(kb.Enter),
		chromedp.Evaluate(`(() => {
  const button = document.activeElement;
  const details = button.closest('details');
  const chart = echarts.getInstanceByDom(details.parentElement.querySelector('[data-chart-canvas]'));
  const toggled = button.getAttribute('aria-pressed') === 'false' &&
   getComputedStyle(button).outlineWidth === '2px' && details.querySelectorAll('tbody tr').length === 0;
  chart.dispatchAction({type:'legendToggleSelect', name:button.textContent});
  return toggled && button.getAttribute('aria-pressed') === 'true' &&
   details.querySelectorAll('tbody tr').length === 3;
 })()`, &selected),
		emulation.SetEmulatedMedia().WithMedia("print"),
		chromedp.Evaluate(`document.querySelector('.report-table').offsetHeight === 218 &&
 document.querySelector('.link-hint').offsetHeight === 0 &&
 Array.from(document.querySelectorAll('details')).every(d => d.offsetHeight === 0)`, &printed),
	))
	require.Len(t, values, len(chartBuilders))
	for _, text := range values {
		require.NotEmpty(t, text)
	}
	require.Contains(t, values[0], "25 %")
	require.True(t, focus)
	require.True(t, selected)
	require.True(t, printed)
	require.True(t, standalone)
	require.Zero(t, externalRequests.Load())
}

// TestStoredDashboardHTML проверяет старый HTML без встроенных действий.
func TestStoredDashboardHTML(t *testing.T) {
	body := []byte("<!doctype html><title>Архив</title><p>Данные</p>")
	w := httptest.NewRecorder()
	require.NoError(t, httplib.WriteDashboard(w, bytes.NewReader(body), nil))
	require.Equal(t, body, w.Body.Bytes())
	require.Contains(
		t,
		w.Header().Get(httplib.ContentSecurityPolicy),
		"script-src 'none';",
	)
}
