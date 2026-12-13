package browser

import (
	"context"
	"fmt"
	"strings"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// RunHTML загружает самодостаточный HTML и выполняет действия с заблокированной сетью.
func (p *Pool) RunHTML(
	ctx context.Context,
	html []byte,
	actions ...chromedp.Action,
) error {
	return p.run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)

		chromedp.ListenTarget(ctx, func(event any) {
			if request, ok := event.(*fetch.EventRequestPaused); ok {
				// Команда CDP ждёт ответ, который обрабатывает тот же слушатель.
				go func() {
					if err := filterRequest(ctx, request); err != nil {
						cancel(fmt.Errorf("filter Chromium request: %w", err))
					}
				}()
			}
		})

		err := fetch.Enable().WithPatterns([]*fetch.RequestPattern{{
			URLPattern:   "*",
			RequestStage: fetch.RequestStageRequest,
		}}).Do(ctx)
		if err == nil {
			err = loadHTML(ctx, html)
		}

		if err == nil {
			err = chromedp.Tasks(actions).Do(ctx)
		}

		if cause := context.Cause(ctx); cause != nil {
			return cause
		}

		return err
	}))
}

func loadHTML(ctx context.Context, html []byte) error {
	if err := chromedp.Navigate("about:blank").Do(ctx); err != nil {
		return err
	}

	frames, err := page.GetFrameTree().Do(ctx)
	if err != nil {
		return fmt.Errorf("get Chromium frame tree: %w", err)
	}

	return page.SetDocumentContent(frames.Frame.ID, string(html)).Do(ctx)
}

func filterRequest(
	ctx context.Context,
	request *fetch.EventRequestPaused,
) error {
	scheme, _, _ := strings.Cut(request.Request.URL, ":")
	if strings.EqualFold(scheme, "about") || strings.EqualFold(scheme, "data") {
		return fetch.ContinueRequest(request.RequestID).Do(ctx)
	}

	return fetch.FailRequest(request.RequestID, network.ErrorReasonBlockedByClient).
		Do(ctx)
}
