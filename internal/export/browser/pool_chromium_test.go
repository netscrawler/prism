//go:build chromium

package browser

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

func TestPoolRestartsChromium(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	pool, err := NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 2)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	var first *chromedp.Browser

	require.NoError(
		t,
		pool.run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
			first = chromedp.FromContext(ctx).Browser

			return nil
		})),
	)
	require.NoError(t, first.Process().Kill())

	select {
	case <-first.LostConnection:
	case <-ctx.Done():
		t.Fatal("Chromium connection did not close")
	}

	var (
		title  string
		second *chromedp.Browser
	)

	require.NoError(t, pool.run(ctx,
		chromedp.Evaluate(`document.title = "restarted"`, &title),
		chromedp.ActionFunc(func(ctx context.Context) error {
			second = chromedp.FromContext(ctx).Browser

			return nil
		}),
	))
	require.NotSame(t, first, second)
	require.Equal(t, "restarted", title)
}

func TestRunHTMLCancelsBlockedChromium(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	pool, err := NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	renderCtx, stop := context.WithCancel(ctx)
	defer stop()

	started := make(chan target.ID, 1)
	finished := make(chan error, 1)

	go func() {
		finished <- pool.RunHTML(renderCtx, []byte(`<p>report</p>`),
			chromedp.ActionFunc(func(ctx context.Context) error {
				tab := chromedp.FromContext(ctx).Target.TargetID

				chromedp.ListenTarget(ctx, func(event any) {
					if _, ok := event.(*runtime.EventConsoleAPICalled); ok {
						select {
						case started <- tab:
						default:
						}
					}
				})

				return chromedp.Evaluate(
					`console.log('started'); new Promise(() => {})`,
					nil,
					awaitPromise,
				).Do(ctx)
			}),
		)
	}()

	var blockedTab target.ID

	select {
	case blockedTab = <-started:
	case err := <-finished:
		t.Fatalf("render finished before Chromium blocked: %v", err)
	case <-ctx.Done():
		t.Fatal("Chromium did not start rendering")
	}

	stop()

	select {
	case err := <-finished:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("Chromium did not stop rendering")
	}

	var tabs []*target.Info

	require.NoError(t, pool.RunHTML(ctx, []byte(`<p>next report</p>`),
		chromedp.ActionFunc(func(ctx context.Context) error {
			browser := chromedp.FromContext(ctx).Browser

			var err error

			tabs, err = target.GetTargets().Do(cdp.WithExecutor(ctx, browser))

			return err
		}),
	))

	for _, tab := range tabs {
		require.NotEqual(t, blockedTab, tab.TargetID)
	}
}

func TestPoolLimitsTabs(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	pool, err := NewPool(os.Getenv("PRISM_EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	started := make(chan *chromedp.Browser, 1)
	firstCtx, cancelFirst := context.WithCancel(ctx)

	defer cancelFirst()

	firstErr := make(chan error, 1)
	go func() {
		firstErr <- pool.run(firstCtx, chromedp.ActionFunc(func(ctx context.Context) error {
			started <- chromedp.FromContext(ctx).Browser

			<-ctx.Done()

			return ctx.Err()
		}))
	}()

	var first *chromedp.Browser

	select {
	case first = <-started:
	case err := <-firstErr:
		t.Fatalf("start Chromium: %v", err)
	case <-ctx.Done():
		t.Fatal("Chromium did not start")
	}

	waitCtx, cancelWait := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancelWait()

	require.ErrorIs(t, pool.run(waitCtx), context.DeadlineExceeded)

	cancelFirst()
	require.ErrorIs(t, <-firstErr, context.Canceled)

	var second *chromedp.Browser

	require.NoError(
		t,
		pool.run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
			second = chromedp.FromContext(ctx).Browser

			return nil
		})),
	)
	require.Same(t, first, second)
}
