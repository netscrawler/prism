// Package layout описывает представление отчёта в экспорте v2.
package layout

import (
	"path"
	"strings"
	"unicode"
)

// Format определяет формат выходного файла.
type Format string

// Форматы выходных файлов.
const (
	FormatHTML Format = "html"
	FormatPDF  Format = "pdf"
	FormatPNG  Format = "png"
	FormatXLSX Format = "xlsx"
	FormatCSV  Format = "csv"
	FormatText Format = "text"
)

// Report содержит свойства узла snk.report.
type Report struct {
	Title    string   `json:"title"`
	FileName string   `json:"file_name,omitempty"`
	Formats  []Format `json:"formats"`
	Layout   Layout   `json:"layout"`
}

// Layout задаёт страницу и строки одной или нескольких вкладок.
type Layout struct {
	Page Page  `json:"page"`
	Tabs []Tab `json:"tabs,omitzero"`
	Rows []Row `json:"rows,omitzero"`
}

// Page задаёт ориентацию A4, заголовок и колонтитулы.
type Page struct {
	Orientation string `json:"orientation"`
	Title       string `json:"title,omitempty"`
	Header      string `json:"header,omitempty"`
	Footer      string `json:"footer,omitempty"`
}

// Tab группирует строки на именованной вкладке.
type Tab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Rows  []Row  `json:"rows"`
}

// Row содержит блоки в порядке слева направо.
type Row struct {
	Blocks []Block `json:"blocks"`
}

// CleanFileName очищает основу имени файла, при необходимости используя запасную.
func CleanFileName(name, fallback string) string {
	cleaned := cleanName(name)
	if cleaned == "" {
		return cleanName(fallback)
	}

	return cleaned
}

func cleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, name)

	volume, rest, found := strings.Cut(name, ":")
	if found && len(volume) == 1 && unicode.IsLetter(rune(volume[0])) {
		name = rest
	}

	name = strings.TrimSpace(strings.ReplaceAll(name, "..", ""))
	if name == "." || name == "/" {
		return ""
	}

	return name
}
