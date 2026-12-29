// Package snapshot готовит автономный документ из видимых панелей дашборда.
package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"prism/internal/export/browser"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// ErrTooLarge означает, что снимок нельзя вывести целиком.
var ErrTooLarge = errors.New("dashboard snapshot exceeds render limits")

//go:embed all:dist
var bundle embed.FS

// Render собирает HTML из подготовленных сервером данных и печатает его для PNG и PDF.
func Render(
	ctx context.Context,
	pool *browser.Pool,
	format, theme, device string,
	data []byte,
) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if len(data) > 32<<20 {
		return nil, ErrTooLarge
	}

	width := 1280
	switch device {
	case "tablet":
		width = 900
	case "phone":
		width = 390
	case "desktop", "":
		device = "desktop"
	default:
		return nil, errors.New("invalid snapshot device")
	}

	if theme == "" {
		theme = "dark"
	}

	if theme != "light" && theme != "dark" {
		return nil, errors.New("invalid snapshot theme")
	}

	doc, err := document(theme, device, data)
	if err != nil || format == "html" {
		return doc, err
	}

	if pool == nil {
		return nil, browser.ErrUnavailable
	}

	if format != "png" && format != "pdf" {
		return nil, errors.New("invalid snapshot format")
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var (
		file []byte
		size struct {
			Overflow bool
			Ready    string
			Height   int64
		}
	)

	err = pool.RunHTML(
		ctx,
		doc,
		emulation.SetDeviceMetricsOverride(int64(width), 800, 1, false),
		chromedp.Poll("!!document.documentElement.dataset.ready", nil),
		chromedp.Evaluate(
			`({
 ready: document.documentElement.dataset.ready,
 height: document.querySelector('main').offsetHeight,
 overflow: Array.from(document.querySelectorAll('main, article, article div:has(> table)'))
   .some(el => el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1)
})`,
			&size,
		),
		chromedp.ActionFunc(func(ctx context.Context) error {
			if size.Ready != "yes" || size.Height < 1 {
				return errors.New("dashboard snapshot failed to render")
			}

			if size.Overflow {
				return ErrTooLarge
			}

			var printErr error

			if format == "png" {
				if size.Height > 16384 {
					return ErrTooLarge
				}

				file, printErr = page.CaptureScreenshot().
					WithCaptureBeyondViewport(true).
					WithClip(&page.Viewport{Width: float64(width), Height: float64(size.Height), Scale: 1}).
					Do(ctx)
			} else {
				file, _, printErr = page.PrintToPDF().
					WithPrintBackground(true).
					WithPaperWidth(float64(width) / 96).
					WithPaperHeight(11.7).
					WithMarginTop(0).
					WithMarginBottom(0).
					WithMarginLeft(0).
					WithMarginRight(0).
					Do(ctx)
			}

			return printErr
		}),
	)
	if err != nil {
		return nil, err
	}

	return file, nil
}

func document(theme, device string, data []byte) ([]byte, error) {
	css, err := bundle.ReadFile("dist/build/snapshot.css")
	if err != nil {
		return nil, fmt.Errorf("build frontend snapshot: %w", err)
	}

	js, err := bundle.ReadFile("dist/build/snapshot.js")
	if err != nil {
		return nil, fmt.Errorf("build frontend snapshot: %w", err)
	}

	hash := sha256.Sum256(js)

	var out bytes.Buffer

	fmt.Fprintf(
		&out,
		`<!doctype html><html lang="ru" data-mantine-color-scheme="%s" data-device="%s"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'sha256-%s'; style-src 'unsafe-inline'; font-src data:; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1"><style>`,
		theme,
		device,
		base64.StdEncoding.EncodeToString(hash[:]),
	)
	out.Write(css)
	out.WriteString(
		`</style></head><body><main></main><script type="application/json" id="data">`,
	)
	json.HTMLEscape(&out, data)
	out.WriteString("</script><script>")
	out.Write(js)
	out.WriteString("</script></body></html>")

	return out.Bytes(), nil
}
