// Package browser управляет Chromium для постраничного рендера.
package browser

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

const (
	startupTimeout = 20 * time.Second
)

// ErrUnavailable означает, что Chromium не настроен или не запустился.
var ErrUnavailable = errors.New("unavailable Chromium pool")

// Pool запускает один Chromium и ограничивает количество вкладок рендера.
type Pool struct {
	allocator     context.Context
	stopAllocator context.CancelFunc
	stop          context.CancelFunc
	tabs          chan struct{}
	startup       chan struct{}
	browser       context.Context
	stopBrowser   context.CancelFunc
}

// NewPool создаёт ленивый пул. Пустой execPath включает поиск Chromium в PATH.
func NewPool(execPath string, concurrency int) (*Pool, error) {
	if concurrency < 1 {
		return nil, errors.New("chromium concurrency must be positive")
	}

	options := []chromedp.ExecAllocatorOption{
		chromedp.Headless,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.DisableGPU,
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("no-sandbox", false),
	}
	if execPath != "" {
		options = append(options, chromedp.ExecPath(execPath))
	}

	lifetime, stop := context.WithCancel(context.Background())
	allocator, stopAllocator := chromedp.NewExecAllocator(lifetime, options...)

	return &Pool{
		allocator:     allocator,
		stopAllocator: stopAllocator,
		stop:          stop,
		tabs:          make(chan struct{}, concurrency),
		startup:       make(chan struct{}, 1),
	}, nil
}

// Close отменяет активные рендеры и завершает Chromium.
func (p *Pool) Close() {
	p.stop()

	p.startup <- struct{}{}

	defer func() { <-p.startup }()

	if p.stopBrowser != nil {
		p.stopBrowser()

		p.stopBrowser = nil
	}

	p.stopAllocator()
}

func (p *Pool) run(ctx context.Context, actions ...chromedp.Action) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.allocator.Done():
		return p.allocator.Err()
	case p.tabs <- struct{}{}:
		defer func() { <-p.tabs }()
	}

	browser, err := p.browserContext(ctx)
	if err != nil {
		return err
	}

	err = runTab(ctx, browser, actions)

	if ctx.Err() != nil {
		return ctx.Err()
	}

	return err
}

func runTab(
	job, browser context.Context,
	actions []chromedp.Action,
) error {
	session, cancelSession := context.WithCancel(browser)
	defer cancelSession()

	stopSession := context.AfterFunc(job, cancelSession)
	defer stopSession()

	executor := chromedp.FromContext(browser).Browser
	cdpContext := cdp.WithExecutor(session, executor)

	profile, err := target.CreateBrowserContext().Do(cdpContext)
	if err != nil {
		return fmt.Errorf("create Chromium profile: %w", err)
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(browser, time.Second)
		defer cancel()

		cleanupContext := cdp.WithExecutor(cleanup, executor)
		//nolint:errcheck,gosec // Профиль мог завершиться вместе с вкладкой или процессом.
		_ = target.DisposeBrowserContext(profile).Do(cleanupContext)
	}()

	// У нового профиля нет окна для вкладки до первого CreateTarget.
	tabID, err := target.CreateTarget("about:blank").
		WithBrowserContextID(profile).
		WithNewWindow(true).
		Do(cdpContext)
	if err != nil {
		return fmt.Errorf("open Chromium tab: %w", err)
	}

	tab, closeTab := chromedp.NewContext(browser, chromedp.WithTargetID(tabID))
	defer closeTab()

	run, cancelRun := context.WithCancel(tab)
	defer cancelRun()

	stopRun := context.AfterFunc(session, cancelRun)
	defer stopRun()

	return chromedp.Run(run, actions...)
}

func (p *Pool) browserContext(ctx context.Context) (context.Context, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.allocator.Done():
		return nil, p.allocator.Err()
	case p.startup <- struct{}{}:
		defer func() { <-p.startup }()
	}

	if err := p.allocator.Err(); err != nil {
		return nil, err
	}

	if p.browser != nil {
		select {
		case <-chromedp.FromContext(p.browser).Browser.LostConnection:
			p.stopBrowser()

			p.browser, p.stopBrowser = nil, nil

		default:
			return p.browser, nil
		}
	}

	return p.startBrowser(ctx)
}

func (p *Pool) startBrowser(ctx context.Context) (context.Context, error) {
	startup, endStartup := context.WithTimeout(ctx, startupTimeout)
	defer endStartup()

	if err := startup.Err(); err != nil {
		return nil, err
	}

	// Контекст процесса переживает инициировавший запуск запрос после успешного старта.
	lifetime, stop := context.WithCancel(p.allocator)
	browser, closeBrowser := chromedp.NewContext(lifetime)
	stopOnTimeout := context.AfterFunc(startup, stop)
	err := chromedp.Run(browser)

	stopOnTimeout()

	if startup.Err() != nil {
		err = startup.Err()
	}

	if err != nil {
		stop()
		closeBrowser()

		return nil, fmt.Errorf("%w: start Chromium: %w", ErrUnavailable, err)
	}

	p.browser = browser
	p.stopBrowser = func() {
		stop()
		closeBrowser()
	}

	return browser, nil
}
