// Package export формирует выходные файлы отчёта из таблиц и layout.
package export

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"support_bot/internal/export/browser"
	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/render/csv"
	"support_bot/internal/export/render/html"
	"support_bot/internal/export/render/text"
	"support_bot/internal/export/render/xlsx"
	"support_bot/internal/export/table"
)

// Input задаёт данные, форматы и параметры отчёта.
type Input struct {
	Tables      map[string]table.Table
	Layout      layout.Layout
	Formats     []layout.Format
	PageContext document.PageContext
	FileName    string
	ReportName  string
	Browser     *browser.Pool
}

// Artifact содержит сформированный файл отчёта.
type Artifact struct {
	Format      layout.Format `json:"format"`
	Name        string        `json:"name"`
	ContentType string        `json:"content_type"`
	Bytes       []byte        `json:"bytes"`
	HTML        *HTMLMetadata `json:"-"`
}

// HTMLMetadata содержит хеши скриптов и серверную карту кликов дашборда.
type HTMLMetadata struct {
	ScriptHashes []string
	ClickMap     document.ClickMap
}

// Output содержит успешные артефакты и ошибки отдельных форматов.
type Output struct {
	Artifacts []Artifact
	Errors    map[layout.Format]error
}

type printPages func(context.Context, []byte, bool, bool, []string, map[string][]string) (browser.Result, error)

// Render возвращает файлы в порядке запрошенных форматов.
func Render(ctx context.Context, in Input) Output {
	var printPaged printPages

	if in.Browser != nil {
		printPaged = in.Browser.RenderWithCharts
	}

	return render(ctx, in, printPaged)
}

func render(ctx context.Context, in Input, printPaged printPages) Output {
	out := Output{Errors: make(map[layout.Format]error)}
	wantPDF := slices.Contains(in.Formats, layout.FormatPDF)
	wantPNG := slices.Contains(in.Formats, layout.FormatPNG)
	wantPaged := wantPDF || wantPNG
	wantHTML := slices.Contains(in.Formats, layout.FormatHTML)
	wantMarkup := wantPaged || wantHTML
	wantXLSX := slices.Contains(in.Formats, layout.FormatXLSX)

	var (
		doc        *document.Doc
		resolveErr error
		markup     []byte
		hashes     []string
		paged      browser.Result
		workbook   []byte
	)

	if wantMarkup || wantXLSX ||
		slices.Contains(in.Formats, layout.FormatText) {
		resolve := document.Resolve
		if wantHTML {
			resolve = document.ResolveDashboard
		} else if wantPDF {
			resolve = document.ResolvePrint
		}

		doc, resolveErr = resolve(
			ctx,
			in.Tables,
			in.Layout,
			in.PageContext,
		)
	}

	htmlErr, xlsxErr := resolveErr, resolveErr

	var (
		chartIDs   []string
		chartPaths map[string]string
	)

	if wantXLSX && resolveErr == nil {
		chartIDs, chartPaths = rasterChartPaths(doc, in)
	}

	if (wantMarkup || len(chartIDs) > 0) && resolveErr == nil {
		rendered, err := html.Render(doc)

		markup, htmlErr = rendered.HTML, err
		hashes = rendered.ScriptHashes
	}

	if wantPaged || len(chartIDs) > 0 {
		paged = renderPages(ctx, printPaged, markup, wantPDF, wantPNG,
			in.PageContext.NodeIndex, chartIDs, doc, htmlErr)
	}

	if wantXLSX && resolveErr == nil {
		xlsxErr = chartImageError(paged, chartIDs, chartPaths)
		if xlsxErr == nil {
			workbook, xlsxErr = xlsx.RenderWithCharts(
				ctx,
				doc,
				in.Layout,
				in.Tables,
				in.PageContext.Location,
				paged.ChartImages,
			)
		}
	}

	name := layout.CleanFileName(in.FileName, in.ReportName)

	for _, format := range in.Formats {
		switch format {
		case layout.FormatHTML:
			out.addHTML(name, markup, hashes, doc, htmlErr)

		case layout.FormatPDF:
			out.add(
				format,
				name+".pdf",
				"application/pdf",
				paged.PDF,
				paged.PDFError,
			)

		case layout.FormatPNG:
			if paged.PNGError != nil {
				out.Errors[format] = paged.PNGError

				continue
			}

			for i, image := range paged.PNG {
				out.add(
					format,
					fmt.Sprintf("%s_p%02d.png", name, i+1),
					"image/png",
					image,
					nil,
				)
			}

		case layout.FormatXLSX:
			out.add(
				format,
				name+".xlsx",
				"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
				workbook,
				xlsxErr,
			)

		case layout.FormatCSV:
			csvDoc, csvErr := doc, resolveErr
			if csvDoc == nil {
				csvDoc, csvErr = document.ResolveTables(
					ctx, in.Tables, in.Layout, in.PageContext,
				)
			}

			out.addCSV(ctx, csvDoc, name, csvErr)

		case layout.FormatText:
			var message []byte

			if resolveErr == nil {
				message = []byte(text.Render(doc))
			}

			out.add(
				format,
				name+".txt",
				"text/plain; charset=utf-8",
				message,
				resolveErr,
			)

		default:
			out.Errors[format] = fmt.Errorf(
				"unsupported export format %q",
				format,
			)
		}
	}

	return out
}

func renderPages(
	ctx context.Context,
	printPaged printPages,
	markup []byte,
	pdf, png bool,
	nodeIndex int,
	chartIDs []string,
	doc *document.Doc,
	htmlErr error,
) browser.Result {
	if htmlErr != nil {
		return browser.Result{
			PDFError:   htmlErr,
			PNGError:   htmlErr,
			ChartError: htmlErr,
		}
	}

	var (
		links   map[string][]string
		linkErr error
	)

	if pdf {
		links, linkErr = doc.PDFLinks()
	}

	if printPaged == nil {
		err := errors.New("a Chromium pool is required for paged export")
		if linkErr == nil {
			linkErr = err
		}

		return browser.Result{PDFError: linkErr, PNGError: err, ChartError: err}
	}

	paged, err := printPaged(
		ctx,
		markup,
		pdf && linkErr == nil,
		png,
		chartIDs,
		links,
	)
	if linkErr != nil {
		paged.PDFError = linkErr
	}

	if err == nil {
		return paged
	}

	if failure, ok := errors.AsType[*browser.PaginationError](err); ok {
		err = document.BlockError{
			Code: failure.Code,
			Path: fmt.Sprintf(
				"/nodes/%d/properties/layout%s",
				nodeIndex,
				failure.Path,
			),
			Message: "Блок не помещается на странице.",
		}
	}

	if len(paged.PDF) == 0 && paged.PDFError == nil {
		paged.PDFError = err
	}

	if len(paged.PNG) == 0 && paged.PNGError == nil {
		paged.PNGError = err
	}

	if len(chartIDs) > 0 && len(paged.ChartImages) == 0 &&
		paged.ChartError == nil {
		paged.ChartError = err
	}

	return paged
}

func rasterChartPaths(
	doc *document.Doc,
	in Input,
) ([]string, map[string]string) {
	var ids []string

	paths := make(map[string]string)
	root := fmt.Sprintf("/nodes/%d/properties/layout", in.PageContext.NodeIndex)

	for tabIndex, tab := range doc.Tabs {
		prefix := root
		if len(in.Layout.Tabs) > 0 {
			prefix = fmt.Sprintf("%s/tabs/%d", root, tabIndex)
		}

		for rowIndex, row := range tab.Rows {
			for blockIndex, block := range row.Blocks {
				if block.Chart == nil {
					continue
				}

				def, ok := layout.ChartDefinition(block.Chart.Kind)
				if ok && !def.Native {
					ids = append(ids, block.ID)
					paths[block.ID] = fmt.Sprintf(
						"%s/rows/%d/blocks/%d", prefix, rowIndex, blockIndex,
					)
				}
			}
		}
	}

	return ids, paths
}

func chartImageError(
	paged browser.Result,
	ids []string,
	paths map[string]string,
) error {
	for _, id := range ids {
		if paged.ChartError == nil && len(paged.ChartImages[id]) > 0 {
			continue
		}

		path := paths[id]
		if failure, ok := errors.AsType[*browser.ChartCaptureError](
			paged.ChartError,
		); ok {
			if failedPath, found := paths[failure.Block]; found {
				path = failedPath
			}
		}

		return document.BlockError{
			Code:    document.RenderFailed,
			Path:    path,
			Message: "Не удалось получить снимок графика в Chromium.",
		}
	}

	return nil
}

func (out *Output) add(
	format layout.Format,
	name, mime string,
	data []byte,
	err error,
) {
	if err != nil {
		out.Errors[format] = err

		return
	}

	out.Artifacts = append(
		out.Artifacts,
		Artifact{Format: format, Name: name, ContentType: mime, Bytes: data},
	)
}

func (out *Output) addHTML(
	name string, markup []byte, hashes []string, doc *document.Doc, err error,
) {
	var clicks document.ClickMap

	if err == nil {
		clicks, err = doc.ClickMap()
	}

	if err != nil {
		out.Errors[layout.FormatHTML] = err

		return
	}

	out.Artifacts = append(out.Artifacts, Artifact{
		Format:      layout.FormatHTML,
		Name:        name + ".html",
		ContentType: "text/html; charset=utf-8",
		Bytes:       markup,
		HTML:        &HTMLMetadata{ScriptHashes: hashes, ClickMap: clicks},
	})
}

func (out *Output) addCSV(
	ctx context.Context,
	doc *document.Doc,
	name string,
	resolveErr error,
) {
	if resolveErr != nil {
		out.Errors[layout.FormatCSV] = resolveErr

		return
	}

	files, err := csv.Render(ctx, doc, name)
	if err != nil {
		out.Errors[layout.FormatCSV] = err

		return
	}

	for _, file := range files {
		out.add(
			layout.FormatCSV,
			file.Name,
			"text/csv; charset=utf-8",
			file.Bytes,
			nil,
		)
	}
}
