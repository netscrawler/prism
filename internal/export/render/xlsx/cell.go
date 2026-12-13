package xlsx

import (
	"strings"
	"time"
	"unicode/utf16"

	"support_bot/internal/export/document"
	"support_bot/internal/export/format"

	"github.com/xuri/excelize/v2"
)

const (
	bookFont      = "Arial"
	reportRule    = "#E6E9EE"
	reportHeader  = "#EEF1F4"
	reportMuted   = "#4C5773"
	reportZebra   = "#F7F9FB"
	borderGrid    = "grid"
	borderDivider = bottomSide
)

type cellStyle struct {
	decor    document.Decoration
	numFmt   string
	align    string
	border   string
	fontSize float64
	wrap     bool
}

func (w *reportWriter) styleID(key cellStyle) (int, error) {
	if id, found := w.styles[key]; found {
		return id, nil
	}

	style := excelize.Style{Font: &excelize.Font{
		Family: bookFont,
		Size:   key.fontSize,
		Color:  hexColor(key.decor.FG),
		Bold:   key.decor.Bold,
		Italic: key.decor.Italic,
	}, Alignment: &excelize.Alignment{
		Horizontal: key.align, Vertical: "center", WrapText: key.wrap,
	}}
	if key.numFmt != "" {
		style.CustomNumFmt = &key.numFmt
	}

	if key.decor.BG != "" {
		style.Fill = excelize.Fill{
			Type:    "pattern",
			Pattern: 1,
			Color:   []string{hexColor(key.decor.BG)},
		}
	}

	switch key.border {
	case borderGrid:
		for _, side := range []string{topSide, bottomSide, "left", rightSide} {
			style.Border = append(
				style.Border,
				excelize.Border{
					Type:  side,
					Color: hexColor(reportRule),
					Style: 1,
				},
			)
		}

	case borderDivider:
		style.Border = []excelize.Border{
			{Type: "bottom", Color: "D9DEE5", Style: 1},
		}
	}

	id, err := w.book.NewStyle(&style)
	if err != nil {
		return 0, err
	}

	w.styles[key] = id

	return id, nil
}

func (w *reportWriter) writeCell(
	row int,
	span columnSpan,
	value any,
	key cellStyle,
) error {
	if err := validateCellText(value); err != nil {
		return err
	}

	start, err := excelize.CoordinatesToCellName(span.first, row)
	if err != nil {
		return err
	}

	end := start
	if span.width > 1 {
		end, err = excelize.CoordinatesToCellName(span.first+span.width-1, row)
		if err != nil {
			return err
		}

		if mergeErr := w.book.MergeCell(w.sheet, start, end); mergeErr != nil {
			return mergeErr
		}
	}

	if setErr := w.book.SetCellValue(w.sheet, start, value); setErr != nil {
		return setErr
	}

	id, err := w.styleID(key)
	if err != nil {
		return err
	}

	return w.book.SetCellStyle(w.sheet, start, end, id)
}

func validateCellText(value any) error {
	text, ok := value.(string)
	if !ok || len(text) <= excelize.TotalCellChars {
		return nil
	}

	units := 0
	for _, character := range text {
		units += utf16.RuneLen(character)
		if units > excelize.TotalCellChars {
			return excelize.ErrCellCharsLength
		}
	}

	return nil
}

func (w *reportWriter) writeValue(
	row int,
	span columnSpan,
	cell document.Cell,
	key cellStyle,
) error {
	value, numFmt := reportCellValue(cell, w.location)

	key.numFmt = numFmt

	return w.writeCell(row, span, value, key)
}

func reportCellValue(cell document.Cell, loc *time.Location) (any, string) {
	if format.IsExcelText(cell.NumFmt) {
		return cell.Text, ""
	}

	switch value := cell.Raw.(type) {
	case string, bool:
		return cell.Text, ""
	case nil:
		if cell.Text != "" {
			return cell.Text, ""
		}

	case time.Duration:
		if value < 0 {
			// Книга с календарём 1900 не отображает отрицательное время.
			return cell.Text, ""
		}

		return float64(value) / float64(24*time.Hour), cell.NumFmt

	case time.Time:
		local := value.In(loc)
		if local.Year() < 1900 || local.Year() > 9999 {
			return cell.Text, ""
		}

		return local, cell.NumFmt
	}

	return cell.Raw, cell.NumFmt
}

func hexColor(value string) string {
	return strings.TrimPrefix(value, "#")
}
