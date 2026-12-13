//go:build chromium

package export

import (
	"bytes"
	"context"
	"encoding/xml"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"support_bot/internal/export/browser"
	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestRenderRasterChartsWithPagedFormats(t *testing.T) {
	t.Parallel()

	pool, err := browser.NewPool(os.Getenv("EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()

	in := rasterChartInput()

	in.Browser = pool
	in.Formats = []layout.Format{
		layout.FormatXLSX,
		layout.FormatPDF,
		layout.FormatPNG,
	}

	out := Render(ctx, in)
	require.Empty(t, out.Errors)
	require.GreaterOrEqual(t, len(out.Artifacts), 4)
	require.Equal(t, layout.FormatXLSX, out.Artifacts[0].Format)
	require.Equal(t, layout.FormatPDF, out.Artifacts[1].Format)
	require.True(t, bytes.HasPrefix(out.Artifacts[1].Bytes, []byte("%PDF")))

	for _, artifact := range out.Artifacts[2:] {
		require.Equal(t, layout.FormatPNG, artifact.Format)

		_, err := png.DecodeConfig(bytes.NewReader(artifact.Bytes))
		require.NoError(t, err)
	}

	assertRasterWorkbook(t, out.Artifacts[0].Bytes)
}

func TestRenderRasterChartsAfterPaginationError(t *testing.T) {
	t.Parallel()

	pool, err := browser.NewPool(os.Getenv("EXPORT_CHROMIUM_PATH"), 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()

	in := rasterChartInput()

	in.Browser = pool
	in.Formats = []layout.Format{
		layout.FormatXLSX,
		layout.FormatPDF,
		layout.FormatPNG,
	}
	in.Layout.Tabs = append(in.Layout.Tabs, layout.Tab{
		ID:    "overflow",
		Title: "Приложение",
		Rows: []layout.Row{{Blocks: []layout.Block{{
			ID: "oversized", Type: layout.BlockTypeText, Width: 12,
			Text: strings.Repeat("Подробности отчёта\n\n", 80),
		}}}},
	})

	out := Render(ctx, in)
	require.Len(t, out.Errors, 2)

	for _, format := range in.Formats[1:] {
		var failure document.BlockError

		require.ErrorAs(t, out.Errors[format], &failure)
		require.Equal(t, "block_too_tall", failure.Code)
		require.Equal(
			t,
			"/nodes/3/properties/layout/tabs/2/rows/0/blocks/0",
			failure.Path,
		)
	}

	require.Len(t, out.Artifacts, 1)
	require.Equal(t, layout.FormatXLSX, out.Artifacts[0].Format)
	assertRasterWorkbook(t, out.Artifacts[0].Bytes)
}

func assertRasterWorkbook(t *testing.T, data []byte) {
	t.Helper()

	book, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, book.Close()) })

	assertRasterPictures(
		t,
		book,
		"Сводка",
		"xl/drawings/drawing1.xml",
		[]string{"A1", "Y1", "A13", "Y13"},
	)
	assertRasterPictures(
		t,
		book,
		"Потоки",
		"xl/drawings/drawing2.xml",
		[]string{"Y1"},
	)

	for _, source := range []struct {
		sheet, cell, value string
	}{
		{"Sales", "C2", "40"},
		{"Totals", "A2", "70"},
	} {
		tables, err := book.GetTables(source.sheet)
		require.NoError(t, err)
		require.Len(t, tables, 1)

		value, err := book.GetCellValue(
			source.sheet,
			source.cell,
			excelize.Options{RawCellValue: true},
		)
		require.NoError(t, err)
		require.Equal(t, source.value, value)
	}
}

func assertRasterPictures(
	t *testing.T,
	book *excelize.File,
	sheet, path string,
	anchors []string,
) {
	t.Helper()

	cells, err := book.GetPictureCells(sheet)
	require.NoError(t, err)
	require.ElementsMatch(t, anchors, cells)

	type marker struct {
		Col    int `xml:"col"`
		ColOff int `xml:"colOff"`
		Row    int `xml:"row"`
		RowOff int `xml:"rowOff"`
	}

	var drawing struct {
		Pictures []struct {
			From marker `xml:"from"`
			To   marker `xml:"to"`
		} `xml:"twoCellAnchor"`
	}

	payload, exists := book.Pkg.Load(path)
	require.True(t, exists)
	require.NoError(t, xml.Unmarshal(payload.([]byte), &drawing))
	require.Len(t, drawing.Pictures, len(anchors))

	for _, anchor := range anchors {
		pictures, err := book.GetPictures(sheet, anchor)
		require.NoError(t, err)
		require.Len(t, pictures, 1)
		require.Equal(t, ".png", pictures[0].Extension)

		picture, err := png.DecodeConfig(bytes.NewReader(pictures[0].File))
		require.NoError(t, err)
		require.Positive(t, picture.Width)
		require.Positive(t, picture.Height)

		title, err := book.GetCellValue(sheet, anchor)
		require.NoError(t, err)
		require.Empty(t, title)
	}

	for _, picture := range drawing.Pictures {
		require.LessOrEqual(t, picture.To.Col, picture.From.Col+24)
		require.LessOrEqual(t, picture.To.Row, picture.From.Row+11)

		if picture.To.Col == picture.From.Col+24 {
			require.Zero(t, picture.To.ColOff)
		}

		if picture.To.Row == picture.From.Row+11 {
			require.Zero(t, picture.To.RowOff)
		}
	}
}
