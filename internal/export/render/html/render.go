// Package html отображает разрешённый документ в HTML.
package html

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"

	"support_bot/internal/export/document"
)

// Result содержит HTML отчёта и CSP-хеши его встроенных скриптов.
type Result struct {
	HTML         []byte
	ScriptHashes []string
}

//go:embed *.gohtml report.css
var assets embed.FS

var reportTemplate = template.Must(
	template.New("report.gohtml").Funcs(template.FuncMap{
		"alignment":    columnAlignment,
		"columnWidths": columnWidths,
		"cssColor":     cssColor,
		"miniBar":      miniBar,
		"tableGroups":  tableGroups,
		"totalCells":   totalCells,
	}).ParseFS(assets, "*.gohtml", "report.css"),
)

// Render формирует самодостаточный HTML разрешённого документа.
func Render(doc *document.Doc) (Result, error) {
	var output bytes.Buffer

	err := reportTemplate.ExecuteTemplate(&output, "report.gohtml", doc)
	if err != nil {
		return Result{}, fmt.Errorf("render report HTML: %w", err)
	}

	return Result{HTML: output.Bytes()}, nil
}
