//go:build chromium

package browser_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/export/browser"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestRunHTMLBlocksExternalImages(t *testing.T) {
	t.Parallel()

	var requests atomic.Int64

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}),
	)
	t.Cleanup(server.Close)

	pool, err := browser.NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	html := fmt.Sprintf(`<!doctype html><html><body>
<img src="%s/pixel" alt="external">
<img src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7" alt="embedded">
</body></html>`, server.URL)

	var widths []int

	require.NoError(t, pool.RunHTML(
		ctx,
		[]byte(html),
		chromedp.Poll(
			`document.images.length === 2 && [...document.images].every(img => img.complete)`,
			nil,
		),
		chromedp.Evaluate(
			`[...document.images].map(img => img.naturalWidth)`,
			&widths,
		),
	))
	require.Zero(t, requests.Load())
	require.Equal(t, []int{0, 1}, widths)
}
