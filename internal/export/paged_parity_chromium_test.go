//go:build chromium

package export

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"support_bot/internal/export/browser"
	"support_bot/internal/export/layout"

	"github.com/stretchr/testify/require"
)

func TestKitchenPNGMatchesPDF(t *testing.T) {
	t.Parallel()

	const maxDifference = 0.01

	in := kitchenInput(t)

	in.Formats = []layout.Format{layout.FormatPDF, layout.FormatPNG}

	pool, err := browser.NewPool(os.Getenv("EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	in.Browser = pool

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	out := Render(ctx, in)
	require.Empty(t, out.Errors)
	require.Greater(t, len(out.Artifacts), 2)
	require.Equal(t, layout.FormatPDF, out.Artifacts[0].Format)
	requireKitchenPDFText(
		ctx,
		t,
		out.Artifacts[0].Bytes,
		in.Tables["orders"].Rows,
	)

	dir := t.TempDir()
	cmd := exec.CommandContext(
		ctx, "pdftoppm", "-png", "-r", "192", "-", filepath.Join(dir, "page"),
	)

	cmd.Stdin = bytes.NewReader(out.Artifacts[0].Bytes)

	diagnostic, err := cmd.CombinedOutput()
	require.NoError(
		t,
		err,
		"для растеризации PDF нужен pdftoppm: %s",
		diagnostic,
	)

	pages, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, pages, len(out.Artifacts)-1)

	for i, page := range pages {
		artifact := out.Artifacts[i+1]
		require.Equal(t, layout.FormatPNG, artifact.Format)

		pngPage, err := png.Decode(bytes.NewReader(artifact.Bytes))
		require.NoError(t, err)

		pdfRaster, err := os.ReadFile(filepath.Join(dir, page.Name()))
		require.NoError(t, err)

		pdfPage, err := png.Decode(bytes.NewReader(pdfRaster))
		require.NoError(t, err)

		diff, difference := pagePixelDifference(pngPage, pdfPage)
		t.Logf(
			"%s: PNG %v, PDF %v, различие %.3f%%",
			artifact.Name,
			pngPage.Bounds().Size(),
			pdfPage.Bounds().Size(),
			difference*100,
		)

		if difference > maxDifference {
			path := filepath.Join(
				t.ArtifactDir(),
				fmt.Sprintf("diff-%02d.png", i+1),
			)

			var data bytes.Buffer

			require.NoError(t, png.Encode(&data, diff))
			require.NoError(t, os.WriteFile(path, data.Bytes(), 0o600))
			t.Errorf(
				"%s: различие %.3f%%, допуск %.0f%%, снимок разницы %s",
				artifact.Name,
				difference*100,
				maxDifference*100,
				path,
			)
		}
	}
}

func requireKitchenPDFText(
	ctx context.Context,
	t *testing.T,
	pdf []byte,
	orders [][]any,
) {
	t.Helper()

	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-", "-")

	cmd.Stdin = bytes.NewReader(pdf)

	output, err := cmd.Output()
	require.NoError(t, err, "извлечение текста из PDF")

	text := string(output)
	previous := -1

	for _, row := range orders {
		name := row[0].(string)
		position := strings.Index(text, name)
		require.Greater(
			t,
			position,
			previous,
			"порядок заказов в PDF: %s",
			name,
		)

		previous = position
	}
}

func pagePixelDifference(pngPage, pdfPage image.Image) (*image.Gray, float64) {
	pngBounds, pdfBounds := pngPage.Bounds(), pdfPage.Bounds()
	shared := pngBounds.Intersect(pdfBounds)
	diff := image.NewGray(pngBounds.Union(pdfBounds))

	var changed int

	// Сравниваем в исходных координатах и считаем лишние пиксели на краях.
	for y := diff.Rect.Min.Y; y < diff.Rect.Max.Y; y++ {
		for x := diff.Rect.Min.X; x < diff.Rect.Max.X; x++ {
			point := image.Pt(x, y)
			if point.In(shared) {
				if !pageColorDiffers(pngPage.At(x, y), pdfPage.At(x, y)) {
					continue
				}
			} else if !point.In(pngBounds) && !point.In(pdfBounds) {
				continue
			}

			changed++

			diff.SetGray(x, y, color.Gray{Y: 255})
		}
	}

	pixels := pngBounds.Dx()*pngBounds.Dy() + pdfBounds.Dx()*pdfBounds.Dy() - shared.Dx()*shared.Dy()

	return diff, float64(changed) / float64(pixels)
}

func pageColorDiffers(left, right color.Color) bool {
	const tolerance = 16 * 257 // RGBA возвращает каналы в диапазоне 0–65535.

	lr, lg, lb, _ := left.RGBA()
	rr, rg, rb, _ := right.RGBA()

	return max(lr, rr)-min(lr, rr) > tolerance ||
		max(lg, rg)-min(lg, rg) > tolerance ||
		max(lb, rb)-min(lb, rb) > tolerance
}
