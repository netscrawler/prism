package browser

import (
	"context"
	"errors"
	"fmt"

	"support_bot/assets"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// Result содержит результаты печати, снимки блоков и независимые ошибки форматов.
type Result struct {
	PDF         []byte
	PNG         [][]byte
	ChartImages map[string][]byte
	PDFError    error
	PNGError    error
	ChartError  error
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
	return p.RenderWithCharts(ctx, html, pdf, png, nil)
}

// RenderWithCharts печатает отчёт и снимает указанные блоки в одной вкладке Chromium.
func (p *Pool) RenderWithCharts(
	ctx context.Context,
	html []byte,
	pdf, png bool,
	blockIDs []string,
) (Result, error) {
	var result Result

	paged := pdf || png
	if !paged && len(blockIDs) == 0 {
		return result, nil
	}

	err := p.RunHTML(ctx, html,
		emulation.SetDeviceMetricsOverride(1123, 1123, 2, false),
		chromedp.ActionFunc(func(ctx context.Context) error {
			var pageErr error

			if paged {
				pageErr = result.renderPages(ctx, pdf, png)
			}

			if len(blockIDs) == 0 {
				return pageErr
			}

			if pageErr != nil {
				if _, tooTall := errors.AsType[*PaginationError](
					pageErr,
				); !tooTall {
					return pageErr
				}

				// После частичной пагинации лента нужна заново в этой же вкладке.
				if err := loadHTML(ctx, html); err != nil {
					result.ChartError = fmt.Errorf(
						"reload Chromium report: %w",
						err,
					)

					return pageErr
				}
			}

			result.ChartImages, result.ChartError = captureCharts(
				ctx,
				blockIDs,
				!paged || pageErr != nil,
			)

			return pageErr
		}),
	)

	return result, err
}

func (r *Result) renderPages(ctx context.Context, pdf, png bool) error {
	var geometry pagination

	if err := paginate(&geometry).Do(ctx); err != nil {
		return err
	}

	if pdf {
		r.PDF, r.PDFError = printPDF(ctx)
	}

	if png {
		r.PNG, r.PNGError = capturePages(ctx, geometry.Clips)
	}

	return nil
}

func paginate(geometry *pagination) chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		err := chromedp.Evaluate(assets.Paginate, geometry, awaitPromise).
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

func awaitPromise(params *runtime.EvaluateParams) *runtime.EvaluateParams {
	return params.WithAwaitPromise(true)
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
		shot, err := captureViewport(ctx, clip)
		if err != nil {
			return nil, fmt.Errorf("capture Chromium page: %w", err)
		}

		shots = append(shots, shot)
	}

	return shots, nil
}

func captureViewport(ctx context.Context, clip *page.Viewport) ([]byte, error) {
	return page.CaptureScreenshot().
		WithFormat(page.CaptureScreenshotFormatPng).
		WithCaptureBeyondViewport(true).
		WithClip(clip).
		Do(ctx)
}
