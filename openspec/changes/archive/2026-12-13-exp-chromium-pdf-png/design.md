# Design

## Context

- `exportV2:internal/exporter/browser/browser.go` (тег `chromium`): `Page.setDocumentContent` в `about:blank`, `PrintToPDF` с `PreferCSSPageSize`, скриншоты по `.report-page`. Нет пула, блокировки сети и пагинации по измерениям — добавляются.
- Html и графики — E1.5–E1.6; `init.js` ставит `data-charts-ready`.
- Предпосылки: архивированы E1.1–E1.6. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Пул
`browser.Pool` использует один `chromedp.NewExecAllocator` с флагами `--headless`, `--disable-gpu`, `--no-first-run` и путём к бинарнику из `export.chromium_path`. На каждый рендер создаётся изолированный профиль с одной вкладкой. Первую вкладку профиля Chromium открывает в отдельном окне. Семафор `jobs.concurrency` ограничивает число активных рендеров, по умолчанию до двух. После потери соединения следующий рендер запускает новый процесс под защитой семафора запуска.

### D2. Блокировка сети
`fetch.Enable` с шаблоном `*`: запросы к `about:`/`data:` продолжаются, остальные — `FailRequest(BlockedByClient)`. Документ грузится `Page.setDocumentContent`, поэтому сетевых запросов у корректного html нет; блокировка — защита от ошибки рендера.

### D3. Пагинация
`assets/js/paginate.js` встраивается в бинарник и выполняется через `Runtime.evaluate` для PDF и PNG. CSP-хеши HTML описывают встроенные в него скрипты. Пагинация ждёт `chartsReady`, измеряет секции и строки сетки, распределяет их по страницам A4 с полями и колонтитулами. Таблица делится по `<tr>` с повтором `<thead>`. Каждая вкладка начинается с новой страницы. Для слишком высокого блока `window.__paginationError` содержит код `block_too_tall`, идентификатор блока и его путь в layout.

### D4. Печать и скриншоты
Pdf: `@page{size:A4 portrait|landscape; margin:0}` и `page-break-after` у `.page`, `PrintToPDF` с `PreferCSSPageSize`. Png: `Emulation.setDeviceMetricsOverride` с `deviceScaleFactor:2`, затем `CaptureScreenshot` с `clip` по каждому `.page`. Обе операции в одной вкладке после одной пагинации.

### D5. `Render`
`internal/export.Render(ctx, in Input) (Output{Artifacts, Errors map[Format]error})`: `Resolve` один раз → html → при наличии pdf/png — вкладка, пагинация, печать, скриншоты. Имена: `file_name.html`, `.pdf`, `_p01.png`…

### D6. Тесты с браузером
Тег `chromium` и `task test:chromium` (`go test -tags chromium ./internal/export/...`). В этом наборе — проверка JS-форматтера против `FormatValue` (из E1.6).

## Risks / Trade-offs

- [Chromium отсутствует в окружении разработки] → тесты под тегом; без тега build и обычные тесты проходят. В tasks явная команда проверки с тегом.
- [Метрики шрифтов отличаются вне контейнера] → эталоны E08 снимаются в контейнере с Liberation Sans.
