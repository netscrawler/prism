package browser

import (
	"context"
	"fmt"

	"support_bot/assets"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// Result содержит результаты печати и независимые ошибки форматов.
type Result struct {
	PDF      []byte
	PNG      [][]byte
	PDFError error
	PNGError error
}

// PaginationError указывает на блок, который нельзя разместить на странице.
type PaginationError struct {
	Code  string `json:"code"`
	Path  string `json:"path"`
	Block string `json:"block"`
}

func (e *PaginationError) Error() string {
	return e.Code + ": " + e.Path
}

type pagination struct {
	Clips []*page.Viewport `json:"clips"`
	Error *PaginationError `json:"error"`
}

// Render разбивает отчёт на страницы один раз и печатает запрошенные форматы.
func (p *Pool) Render(
	ctx context.Context,
	html []byte,
	pdf, png bool,
) (Result, error) {
	var result Result

	if !pdf && !png {
		return result, nil
	}

	var geometry pagination

	err := p.RunHTML(ctx, html,
		emulation.SetDeviceMetricsOverride(1123, 1123, 2, false),
		paginate(&geometry),
		chromedp.ActionFunc(func(ctx context.Context) error {
			if pdf {
				result.PDF, result.PDFError = printPDF(ctx)
			}

			if png {
				result.PNG, result.PNGError = capturePages(ctx, geometry.Clips)
			}

			return nil
		}),
	)

	return result, err
}

func paginate(geometry *pagination) chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		err := chromedp.Evaluate(assets.Paginate, geometry, func(params *runtime.EvaluateParams) *runtime.EvaluateParams {
			return params.WithAwaitPromise(true)
		}).
			Do(ctx)
		if err != nil {
			return fmt.Errorf("paginate Chromium report: %w", err)
		}

		if geometry.Error != nil {
			return geometry.Error
		}

		return nil
	})
}

func printPDF(ctx context.Context) ([]byte, error) {
	pdf, _, err := page.PrintToPDF().
		WithPrintBackground(true).
		WithPreferCSSPageSize(true).
		WithMarginTop(0).
		WithMarginRight(0).
		WithMarginBottom(0).
		WithMarginLeft(0).
		Do(ctx)
	if err != nil {
		return nil, fmt.Errorf("print Chromium PDF: %w", err)
	}

	return pdf, nil
}

func capturePages(
	ctx context.Context,
	clips []*page.Viewport,
) ([][]byte, error) {
	shots := make([][]byte, 0, len(clips))
	for _, clip := range clips {
		shot, err := page.CaptureScreenshot().
			WithFormat(page.CaptureScreenshotFormatPng).
			WithCaptureBeyondViewport(true).
			WithClip(clip).
			Do(ctx)
		if err != nil {
			return nil, fmt.Errorf("capture Chromium page: %w", err)
		}

		shots = append(shots, shot)
	}

	return shots, nil
}
