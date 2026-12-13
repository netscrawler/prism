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

		load := chromedp.Tasks{
			fetch.Enable().WithPatterns([]*fetch.RequestPattern{{
				URLPattern:   "*",
				RequestStage: fetch.RequestStageRequest,
			}}),
			chromedp.Navigate("about:blank"),
			chromedp.ActionFunc(func(ctx context.Context) error {
				frames, err := page.GetFrameTree().Do(ctx)
				if err != nil {
					return fmt.Errorf("get Chromium frame tree: %w", err)
				}

				return page.SetDocumentContent(frames.Frame.ID, string(html)).
					Do(ctx)
			}),
		}

		err := load.Do(ctx)
		if err == nil {
			err = chromedp.Tasks(actions).Do(ctx)
		}

		if cause := context.Cause(ctx); cause != nil {
			return cause
		}

		return err
	}))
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
