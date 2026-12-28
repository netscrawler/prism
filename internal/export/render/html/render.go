// Package html отображает разрешённый документ в HTML.
package html

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"

	static "prism/assets"
	"prism/internal/export/document"
	"prism/internal/export/layout"
)

// Result содержит HTML отчёта и CSP-хеши его встроенных скриптов.
type Result struct {
	HTML         []byte
	ScriptHashes []string
}

type reportView struct {
	*document.Doc

	Scripts []inlineScript
}

type inlineScript struct {
	Source template.JS
	hash   string
}

var chartScripts = []inlineScript{
	newInlineScript(static.ECharts),
	newInlineScript(static.ChartInit),
}

var clickScript = newInlineScript(static.DashboardClicks)

// TrustedChartHashes возвращает хеши встроенных скриптов графиков этой сборки.
func TrustedChartHashes() []string {
	hashes := make([]string, 0, len(chartScripts))

	for _, script := range chartScripts {
		hashes = append(hashes, script.hash)
	}

	return hashes
}

// ChartScriptHashes оставляет только скрипты графиков, без действий дашборда.
func ChartScriptHashes(hashes []string) []string {
	var trusted []string

	for _, script := range chartScripts {
		if slices.Contains(hashes, script.hash) {
			trusted = append(trusted, script.hash)
		}
	}

	return trusted
}

func newInlineScript(source string) inlineScript {
	digest := sha256.Sum256([]byte(source))

	return inlineScript{
		Source: template.JS(source),
		hash:   "sha256-" + base64.StdEncoding.EncodeToString(digest[:]),
	}
}

//go:embed *.gohtml report.css
var assets embed.FS

var reportTemplate = template.Must(
	template.New("report.gohtml").Funcs(template.FuncMap{
		"alignment":    columnAlignment,
		"chartHeight":  chartHeight,
		"chartJSON":    chartJSON,
		"columnWidths": layout.ColumnWidths,
		"cssColor":     cssColor,
		"increment":    func(value int) int { return value + 1 },
		"miniBar":      miniBar,
		"tableGroups":  tableGroups,
		"totalRow":     makeTotalRow,
	}).ParseFS(assets, "*.gohtml", "report.css"),
)

// Render формирует самодостаточный HTML разрешённого документа.
func Render(doc *document.Doc) (Result, error) {
	view := reportView{Doc: doc, Scripts: reportScripts(doc)}
	result := Result{}

	for _, script := range view.Scripts {
		result.ScriptHashes = append(result.ScriptHashes, script.hash)
	}

	var output bytes.Buffer

	err := reportTemplate.ExecuteTemplate(&output, "report.gohtml", view)
	if err != nil {
		return Result{}, fmt.Errorf("render report HTML: %w", err)
	}

	result.HTML = output.Bytes()

	return result, nil
}

func reportScripts(doc *document.Doc) []inlineScript {
	if doc == nil {
		return nil
	}

	var charts, clicks bool

	for _, tab := range doc.Tabs {
		for _, row := range tab.Rows {
			for _, block := range row.Blocks {
				charts = charts || block.Chart != nil
				clicks = clicks || block.Click != nil
			}
		}
	}

	var scripts []inlineScript

	if charts {
		scripts = append(scripts, chartScripts...)
	}

	if clicks {
		scripts = append(scripts, clickScript)
	}

	return scripts
}

func chartJSON(chart *document.ChartView) (template.JS, error) {
	// json.Marshal экранирует HTML, включая закрывающий тег script.
	data, err := json.Marshal(chartOption(chart))
	if err != nil {
		return "", fmt.Errorf("encode chart options: %w", err)
	}

	return template.JS(data), nil
}

func chartHeight(height string) string {
	switch height {
	case "s", "l":
		return height
	default:
		return "m"
	}
}
