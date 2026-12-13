package xlsx

import (
	"context"
	"strconv"
	"strings"

	"support_bot/internal/export/document"

	"github.com/xuri/excelize/v2"
)

const (
	sparklineSourceFormat = ";;;"
)

type reportSpark struct {
	location string
	points   []document.SparkPoint
}

func (w *reportWriter) writeMetric(
	metric *document.MetricView,
	row int,
	span columnSpan,
) error {
	labelKey := cellStyle{
		decor: document.Decoration{FG: reportMuted, Bold: true},
	}
	if err := w.writeCell(row, span, metric.Label, labelKey); err != nil {
		return err
	}

	valueKey := cellStyle{decor: document.Decoration{Bold: true}, fontSize: 16}
	if err := w.writeValue(row+1, span, metric.Value, valueKey); err != nil {
		return err
	}

	third := row + 2
	hasSpark := metric.Spark != nil && len(metric.Spark.Points) != 0

	if metric.Delta != nil {
		deltaSpan := span
		if hasSpark {
			deltaSpan.width /= 2

			span.first += deltaSpan.width

			span.width -= deltaSpan.width
		}

		text := metric.Delta.Absolute.Text
		if metric.Delta.Relative != nil {
			text += " (" + metric.Delta.Relative.Text + ")"
		}

		key := cellStyle{
			decor: document.Decoration{FG: metric.Delta.Color, Bold: true},
		}
		if err := w.writeCell(third, deltaSpan, text, key); err != nil {
			return err
		}
	}

	if hasSpark {
		if err := w.writeCell(third, span, nil, cellStyle{}); err != nil {
			return err
		}

		location, err := excelize.CoordinatesToCellName(span.first, third)
		if err != nil {
			return err
		}

		w.sparks = append(
			w.sparks,
			reportSpark{location: location, points: metric.Spark.Points},
		)
	}

	return nil
}

func (w *reportWriter) writeSparkSources(ctx context.Context, row int) error {
	if len(w.sparks) == 0 {
		return nil
	}

	opts := excelize.SparklineOptions{
		Type:     "line",
		Location: make([]string, len(w.sparks)),
		Range:    make([]string, len(w.sparks)),
	}
	name := "'" + strings.ReplaceAll(w.sheet, "'", "''") + "'!"

	// Формат скрывает значения, а строки остаются доступными для sparkline.
	key := cellStyle{numFmt: sparklineSourceFormat}
	for i, spark := range w.sparks {
		first := row
		for _, point := range spark.points {
			if err := ctx.Err(); err != nil {
				return err
			}

			if err := w.writeCell(
				row,
				columnSpan{first: 1, width: 1},
				point.Y,
				key,
			); err != nil {
				return err
			}

			row++
		}

		opts.Location[i] = spark.location
		opts.Range[i] = name + "A" + strconv.Itoa(
			first,
		) + ":A" + strconv.Itoa(
			row-1,
		)
	}

	return w.book.AddSparkline(w.sheet, &opts)
}

func markdownText(view *document.TextView) string {
	var text strings.Builder

	for _, block := range view.Markdown() {
		if text.Len() != 0 {
			text.WriteString("\n\n")
		}

		for i, item := range block.Items {
			if i != 0 {
				text.WriteByte('\n')
			}

			switch block.Kind {
			case "ordered":
				text.WriteString(strconv.Itoa(i+1) + ". ")
			case "unordered":
				text.WriteString("• ")
			}

			for _, inline := range item {
				text.WriteString(inline.Text)
			}
		}
	}

	return text.String()
}
