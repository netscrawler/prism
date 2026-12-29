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

// DashboardClicks содержит обработчики кликов из iframe дашборда.
//
//go:embed js/dashboard-clicks.js
var DashboardClicks string

// Paginate содержит скрипт измерения и подготовки страниц для Chromium.
//
//go:embed js/paginate.js
var Paginate string

// PDFLinks добавляет ссылки в пагинированный DOM перед печатью.
//
//go:embed js/pdf-links.js
var PDFLinks string

// World содержит контуры территорий по кодам Natural Earth.
//
//go:embed world.json
var World string
