// Package assets встраивает статические ресурсы экспорта в исполняемый файл.
package assets

import _ "embed"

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
