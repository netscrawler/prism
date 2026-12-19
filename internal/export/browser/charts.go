package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

const (
	chartViewports = `(async (ids, ribbon) => {
    const blocks = new Map(Array.from(document.querySelectorAll('[data-block-id]'),
        block => [block.dataset.blockId, block]));
    const charts = ids.map(id => blocks.get(id));
    if (ribbon && document.querySelector('[data-chart]')) {
        for (const values of document.querySelectorAll('.chart-values')) values.hidden = true;
        for (const panel of document.querySelectorAll('.report-panel')) {
            panel.style.display = 'block';
        }
        await document.fonts.ready;
        document.dispatchEvent(new Event('change'));
        while (document.body.dataset.chartsReady !== '1') {
            await new Promise(resolve => setTimeout(resolve, 16));
        }
    }

    return charts.map(block => {
        if (!block?.querySelector('[data-chart-canvas] svg')) return null;
        const {x, y, width, height} = block.getBoundingClientRect();
        return {x: x + window.scrollX, y: y + window.scrollY, width, height, scale: 1};
    });
})(%s, %t)`
)

// ChartCaptureError содержит идентификатор блока и причину ошибки захвата.
type ChartCaptureError struct {
	Block string
	Err   error
}

func (e *ChartCaptureError) Error() string {
	return fmt.Sprintf("capture Chromium chart %q: %v", e.Block, e.Err)
}

func (e *ChartCaptureError) Unwrap() error { return e.Err }

func captureCharts(
	ctx context.Context,
	blockIDs []string,
	ribbon bool,
) (map[string][]byte, error) {
	ids, err := json.Marshal(blockIDs)
	if err != nil {
		return nil, fmt.Errorf("encode Chromium chart IDs: %w", err)
	}

	var clips []*page.Viewport

	script := fmt.Sprintf(chartViewports, ids, ribbon)
	if err := chromedp.Evaluate(script, &clips, awaitPromise).
		Do(ctx); err != nil {
		return nil, fmt.Errorf("measure Chromium charts: %w", err)
	}

	if len(clips) != len(blockIDs) {
		return nil, fmt.Errorf(
			"got %d Chromium chart clips for %d blocks",
			len(clips),
			len(blockIDs),
		)
	}

	images := make(map[string][]byte, len(blockIDs))
	for i, clip := range clips {
		id := blockIDs[i]
		if clip == nil || clip.Width <= 0 || clip.Height <= 0 {
			return nil, &ChartCaptureError{
				Block: id,
				Err:   errors.New("block is not rendered"),
			}
		}

		png, err := captureViewport(ctx, clip)
		if err != nil {
			return nil, &ChartCaptureError{Block: id, Err: err}
		}

		images[id] = png
	}

	return images, nil
}
