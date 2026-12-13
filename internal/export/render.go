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
	"support_bot/internal/export/render/html"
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
}

// Output содержит успешные артефакты и ошибки отдельных форматов.
type Output struct {
	Artifacts []Artifact
	Errors    map[layout.Format]error
}

type printPages func(context.Context, []byte, bool, bool) (browser.Result, error)

// Render разрешает документ один раз и возвращает файлы в порядке запрошенных форматов.
func Render(ctx context.Context, in Input) Output {
	var printPaged printPages

	if in.Browser != nil {
		printPaged = in.Browser.Render
	}

	return render(ctx, in, printPaged)
}

func render(ctx context.Context, in Input, printPaged printPages) Output {
	out := Output{Errors: make(map[layout.Format]error)}
	wantPDF := slices.Contains(in.Formats, layout.FormatPDF)
	wantPNG := slices.Contains(in.Formats, layout.FormatPNG)
	wantPaged := wantPDF || wantPNG
	wantMarkup := wantPaged || slices.Contains(in.Formats, layout.FormatHTML)
	wantXLSX := slices.Contains(in.Formats, layout.FormatXLSX)

	var (
		doc        *document.Doc
		resolveErr error
		markup     []byte
		paged      browser.Result
		workbook   []byte
	)

	if wantMarkup || wantXLSX {
		doc, resolveErr = document.Resolve(
			ctx,
			in.Tables,
			in.Layout,
			in.PageContext,
		)
	}

	htmlErr, xlsxErr := resolveErr, resolveErr
	if wantMarkup && resolveErr == nil {
		rendered, err := html.Render(doc)

		markup, htmlErr = rendered.HTML, err
	}

	if wantXLSX && resolveErr == nil {
		workbook, xlsxErr = xlsx.Render(
			ctx,
			doc,
			in.Layout,
			in.Tables,
			in.PageContext.Location,
		)
	}

	if wantPaged {
		if htmlErr != nil {
			paged.PDFError, paged.PNGError = htmlErr, htmlErr
		} else {
			paged = renderPages(
				ctx,
				printPaged,
				markup,
				wantPDF,
				wantPNG,
				in.PageContext.NodeIndex,
			)
		}
	}

	name := layout.CleanFileName(in.FileName, in.ReportName)
	for _, format := range in.Formats {
		switch format {
		case layout.FormatHTML:
			out.add(
				format,
				name+".html",
				"text/html; charset=utf-8",
				markup,
				htmlErr,
			)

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
) browser.Result {
	if printPaged == nil {
		err := errors.New("a Chromium pool is required for paged export")

		return browser.Result{PDFError: err, PNGError: err}
	}

	paged, err := printPaged(ctx, markup, pdf, png)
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

	return paged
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
