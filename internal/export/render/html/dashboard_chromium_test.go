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
	"slices"
	"sync/atomic"
	"testing"
	"time"

	static "support_bot/assets"
	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/pkg/httplib"

	"github.com/chromedp/chromedp"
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
				} catch (error) {
					probeError = String(error);
				}

				parent.postMessage({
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
		ID: "rows", Width: 12, Click: &document.ClickBlock{},
		Table: &document.TableView{
			Columns:   []layout.Column{{Title: "Порядок"}},
			Cells:     [][]document.Cell{{{Text: "Первый"}}, {{Text: "Второй"}}, {{Text: "Третий"}}},
			Clickable: true,
		},
	}}})

	rendered, err := Render(doc)
	require.NoError(t, err)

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

	legacyHTML := bytes.Replace(html, embeddedClickTag, nil, 1)
	legacyHashes := slices.DeleteFunc(slices.Clone(rendered.ScriptHashes), func(hash string) bool {
		return hash == clickScript.hash
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		body, hashes := html, rendered.ScriptHashes
		if r.URL.Query().Has("legacy") {
			body, hashes = legacyHTML, legacyHashes
		}
		assert.NoError(t, httplib.WriteDashboardVersion(w, bytes.NewReader(body), hashes))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")

		query := ""
		if r.URL.Query().Has("legacy") {
			query = "?legacy"
		}

		_, err := fmt.Fprintf(w, `<!doctype html>
			<script>
				const clicks = [];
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
			<iframe src="/version%s" sandbox="allow-scripts" width="1200" height="900"></iframe>`, query)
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
	if path := os.Getenv("EXPORT_CHROMIUM_PATH"); path != "" {
		options = append(options, chromedp.ExecPath(path))
	}

	deadline, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()

	allocator, closeAllocator := chromedp.NewExecAllocator(deadline, options...)
	defer closeAllocator()

	browser, closeBrowser := chromedp.NewContext(allocator)
	defer closeBrowser()

	for _, variant := range []string{"", "?legacy"} {
		var result struct {
			Charts           int              `json:"charts"`
			ControlScriptRan bool             `json:"controlScriptRan"`
			Origin           string           `json:"origin"`
			ProbeError       string           `json:"probeError"`
			Clicks           []map[string]any `json:"clicks"`
		}

		require.NoError(t, chromedp.Run(browser,
			chromedp.Navigate(server.URL+"/"+variant),
			chromedp.Poll("window.result", &result),
		))
		require.Equal(t, len(chartBuilders), result.Charts)
		require.False(t, result.ControlScriptRan)
		require.Empty(t, result.ProbeError)
		require.Equal(t, "null", result.Origin)
		require.Equal(t, []map[string]any{
			{"type": "on_click", "block_id": "rows", "row_index": float64(2)},
			{"type": "on_click", "block_id": "bubble", "row_index": float64(2)},
			{"type": "on_click", "block_id": "radar", "row_index": float64(2)},
		}, result.Clicks)
	}
	require.Zero(t, externalRequests.Load())
}
