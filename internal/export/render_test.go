package export

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"support_bot/internal/export/browser"
	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"

	"github.com/stretchr/testify/require"
)

func TestRenderKeepsSuccessfulFormats(t *testing.T) {
	t.Parallel()

	printFailure := errors.New("test PDF failure")
	printed := 0
	out := render(t.Context(), Input{
		Formats: []layout.Format{
			layout.FormatPNG,
			layout.FormatPDF,
			layout.FormatHTML,
			layout.FormatXLSX,
		},
		PageContext: document.PageContext{Title: "Заказы"},
		FileName:    "../за\r\nказы",
		ReportName:  "fallback",
	}, func(_ context.Context, html []byte, pdf, png bool) (browser.Result, error) {
		printed++

		require.True(t, pdf && png)
		require.Contains(t, string(html), "<title>Заказы</title>")

		return browser.Result{
			PDFError: printFailure,
			PNG:      [][]byte{[]byte("first"), []byte("second")},
		}, nil
	})

	require.Equal(t, 1, printed)
	require.Len(t, out.Errors, 2)
	require.ErrorIs(t, out.Errors[layout.FormatPDF], printFailure)
	require.ErrorContains(
		t,
		out.Errors[layout.FormatXLSX],
		"unsupported export format",
	)
	require.Len(t, out.Artifacts, 3)
	require.Equal(
		t,
		Artifact{
			layout.FormatPNG,
			"заказы_p01.png",
			"image/png",
			[]byte("first"),
		},
		out.Artifacts[0],
	)
	require.Equal(
		t,
		Artifact{
			layout.FormatPNG,
			"заказы_p02.png",
			"image/png",
			[]byte("second"),
		},
		out.Artifacts[1],
	)
	require.Equal(t, layout.FormatHTML, out.Artifacts[2].Format)
	require.Equal(t, "заказы.html", out.Artifacts[2].Name)
	require.Equal(t, "text/html; charset=utf-8", out.Artifacts[2].ContentType)
	require.Contains(t, string(out.Artifacts[2].Bytes), "<title>Заказы</title>")
}

func TestRenderAddsFullPaginationErrorPath(t *testing.T) {
	t.Parallel()

	out := render(t.Context(), Input{
		Formats: []layout.Format{
			layout.FormatHTML,
			layout.FormatPDF,
			layout.FormatPNG,
		},
		PageContext: document.PageContext{NodeIndex: 2},
		ReportName:  "orders",
	}, func(context.Context, []byte, bool, bool) (browser.Result, error) {
		return browser.Result{}, fmt.Errorf(
			"paginate: %w",
			&browser.PaginationError{
				Code:  "block_too_tall",
				Path:  "/tabs/0/rows/2/blocks/1",
				Block: "oversized",
			},
		)
	})

	require.Len(t, out.Artifacts, 1)
	require.Equal(t, "orders.html", out.Artifacts[0].Name)
	require.Len(t, out.Errors, 2)

	for _, format := range []layout.Format{layout.FormatPDF, layout.FormatPNG} {
		var failure document.BlockError

		require.ErrorAs(t, out.Errors[format], &failure)
		require.Equal(t, "block_too_tall", failure.Code)
		require.Equal(
			t,
			"/nodes/2/properties/layout/tabs/0/rows/2/blocks/1",
			failure.Path,
		)
	}
}

func TestRenderHTMLWithoutChromium(t *testing.T) {
	t.Parallel()

	out := Render(t.Context(), Input{
		Formats:    []layout.Format{layout.FormatHTML, layout.FormatPDF},
		ReportName: "orders",
	})

	require.Len(t, out.Artifacts, 1)
	require.Equal(t, "orders.html", out.Artifacts[0].Name)
	require.Len(t, out.Errors, 1)
	require.ErrorContains(t, out.Errors[layout.FormatPDF], "Chromium pool")
}
