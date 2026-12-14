// Package text формирует текстовые сообщения в HTML-разметке Telegram.
package text

import (
	"html"
	"strconv"
	"strings"

	"support_bot/internal/export/document"
)

// Render формирует сообщение из заголовков, текста и метрик документа.
func Render(doc *document.Doc) string {
	var parts []string

	for _, tab := range doc.Tabs {
		for _, row := range tab.Rows {
			for _, block := range row.Blocks {
				if part := renderBlock(block); part != "" {
					parts = append(parts, part)
				}
			}
		}
	}

	return strings.Join(parts, "\n")
}

func renderBlock(block document.Block) string {
	switch {
	case block.Heading != nil:
		return html.EscapeString(block.Heading.Text)
	case block.Text != nil:
		return renderMarkdown(block.Text)
	case block.Metric != nil:
		return renderMetric(block.Metric)
	default:
		return ""
	}
}

func renderMetric(metric *document.MetricView) string {
	value := html.EscapeString(metric.Value.Text)
	if metric.Label != "" {
		value = html.EscapeString(metric.Label) + ": " + value
	}

	if metric.Delta == nil {
		return value
	}

	delta := html.EscapeString(metric.Delta.Absolute.Text)
	if metric.Delta.Relative != nil {
		delta += ", " + html.EscapeString(metric.Delta.Relative.Text)
	}

	return value + " (" + delta + ")"
}

func renderMarkdown(view *document.TextView) string {
	var markup strings.Builder

	for i, block := range view.Markdown() {
		if i != 0 {
			markup.WriteString("\n\n")
		}

		for j, item := range block.Items {
			if j != 0 {
				markup.WriteByte('\n')
			}

			switch block.Kind {
			case "ordered":
				markup.WriteString(strconv.Itoa(j+1) + ". ")
			case "unordered":
				markup.WriteString("• ")
			}

			for _, inline := range item {
				markup.WriteString(renderInline(inline))
			}
		}
	}

	return markup.String()
}

func renderInline(inline document.MarkdownInline) string {
	text := html.EscapeString(inline.Text)
	switch inline.Kind {
	case "strong":
		return "<b>" + text + "</b>"
	case "em":
		return "<i>" + text + "</i>"
	case "link":
		href := html.EscapeString(inline.URL)

		return `<a href="` + href + `">` + text + "</a>"

	default:
		return text
	}
}
