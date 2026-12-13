// Package assets встраивает шаблоны и другие статические ресурсы в исполняемый файл.
package assets

import "embed"

// FontFS содержит встроенные шрифты для генерации отчётов.
//
//go:embed fonts/*.ttf
var FontFS embed.FS

// ECharts содержит полную сборку Apache ECharts для HTML-отчётов.
//
//go:embed js/echarts.min.js
var ECharts string

// ChartInit содержит скрипт отрисовки графиков HTML-отчёта.
//
//go:embed js/init.js
var ChartInit string

// Paginate содержит скрипт измерения и подготовки страниц для Chromium.
//
//go:embed js/paginate.js
var Paginate string
