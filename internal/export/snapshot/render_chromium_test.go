//go:build chromium

package snapshot

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"prism/internal/export/browser"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestSnapshot(t *testing.T) {
	t.Parallel()

	pool, err := browser.NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()

	const data = `{
	  "name":"Продажи","titles":{"a":"Выручка","b":"Текст"},
	  "items":[{"panel":"a"}],
	  "tabs":[{"id":"Детали","items":[{"group":{"id":"Город · Омск","panels":["b"]}}]}],
	  "panels":{
	    "a":{"visualization":{"kind":"line","label":"Сумма","points":[
	      {"x":"Март","position":0,"y":7},{"x":"Май","position":1,"y":3}]}},
	    "b":{"static":{"kind":"text","content":"</script><script>window.injected=true</script>"}}
	  }
	}`

	doc, err := Render(ctx, nil, "html", "dark", "desktop", []byte(data))
	require.NoError(t, err)

	var printed, color string

	require.NoError(t, pool.RunHTML(
		ctx,
		doc,
		chromedp.Poll("document.documentElement.dataset.ready === 'yes'", nil),
		chromedp.Evaluate("document.body.innerText", &printed),
		chromedp.Evaluate(
			"getComputedStyle(document.querySelector('article')).backgroundColor",
			&color,
		),
		chromedp.Poll(
			"!window.injected && document.querySelector('canvas')?.width > 0",
			nil,
		),
	))
	require.Equal(t, "rgb(13, 17, 26)", color)
	require.Contains(t, printed, "Город · Омск")
	require.Contains(
		t,
		printed,
		"</script><script>window.injected=true</script>",
	)

	image, err := Render(ctx, pool, "png", "light", "phone", []byte(data))
	require.NoError(t, err)

	config, err := png.DecodeConfig(bytes.NewReader(image))
	require.NoError(t, err)
	require.Equal(t, 390, config.Width)
	require.Positive(t, config.Height)

	pdf, err := Render(ctx, pool, "pdf", "light", "tablet", []byte(data))
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pdf, []byte("%PDF-")))
}

func TestSnapshotWideTable(t *testing.T) {
	t.Parallel()

	pool, err := browser.NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	for _, n := range []int{14, 100} {
		cells := strings.Repeat(`"42",`, n-1) + `"42"`
		data := `{"name":"Sales","items":[{"panel":"a"}],"panels":{"a":{"visualization":{"kind":"table","columns":[` + cells + `],"rows":[[` + cells + `]]}}}}`
		file, err := Render(
			t.Context(),
			pool,
			"pdf",
			"light",
			"phone",
			[]byte(data),
		)

		if n == 14 {
			require.NoError(t, err)
			require.NotEmpty(t, file)
		} else {
			require.ErrorIs(t, err, ErrTooLarge)
			require.Empty(t, file)
		}
	}
}
