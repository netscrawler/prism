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

	"support_bot/internal/pkg/httplib"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDashboardSandbox проверяет запуск графиков и ограничения CSP в iframe ЛК.
func TestDashboardSandbox(t *testing.T) {
	const observer = `
		window.addEventListener("load", () => {
			function collect() {
				if (document.body.dataset.chartsReady !== "1") {
					requestAnimationFrame(collect);
					return;
				}
				parent.postMessage({
					charts: document.querySelectorAll("[data-chart-canvas] svg:has(path)").length,
					controlScriptRan: window.controlScriptRan === true,
				}, "*");
			}
			collect();
		});
	`

	rendered, err := Render(resolveCharts(t))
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

	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) {
		assert.NoError(
			t,
			httplib.WriteDashboard(
				w,
				bytes.NewReader(html),
				rendered.ScriptHashes,
			),
		)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")

		_, err := fmt.Fprint(w, `<!doctype html>
			<script>
				addEventListener("message", (event) => {
					if (event.source === document.querySelector("iframe").contentWindow) {
						window.result = { ...event.data, origin: event.origin };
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
	if path := os.Getenv("EXPORT_CHROMIUM_PATH"); path != "" {
		options = append(options, chromedp.ExecPath(path))
	}

	deadline, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()

	allocator, closeAllocator := chromedp.NewExecAllocator(deadline, options...)
	defer closeAllocator()

	browser, closeBrowser := chromedp.NewContext(allocator)
	defer closeBrowser()

	var result struct {
		Charts           int    `json:"charts"`
		ControlScriptRan bool   `json:"controlScriptRan"`
		Origin           string `json:"origin"`
	}

	require.NoError(t, chromedp.Run(browser,
		chromedp.Navigate(server.URL),
		chromedp.Poll("window.result", &result),
	))
	require.Equal(t, len(chartBuilders), result.Charts)
	require.False(t, result.ControlScriptRan)
	require.Equal(t, "null", result.Origin)
	require.Zero(t, externalRequests.Load())
}
