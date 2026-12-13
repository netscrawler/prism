# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`; для задач с браузером — `task test:chromium`.
> Предусловие: EXP-1, E2.1 в архиве. Ponytail full.

## 1. Нативные диаграммы

- [x] 1.1 Отображение 9 видов на excelize (D1), размер по блоку (D2). Тесты: для каждого вида разобрать `xl/charts/chartN.xml` и проверить тип, порядок и цвета серий, `grouping=stacked`, `barDir`, вторую ось у combo, формат оси, положение легенды, ссылки рядов на лист данных. Проверка: `go test ./internal/export/render/xlsx/...`.

## 2. Картинки

- [x] 2.1 Скриншоты блоков ненативных видов в `Render` и вставка картинок (D3). Тесты под тегом: 5 видов — картинка в месте блока, данные на листе данных; без chromium — `render_failed` для xlsx. Проверка: `task test:chromium`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run` и `task test:chromium`, вывод приложить. E06 закрыт.

## Результаты проверки

- `CGO_ENABLED=1 go build ./...` и `go test ./...` завершились с кодом `0`.
- `go tool golangci-lint run` вывел `0 issues`.
- `task test:chromium` завершился с кодом `0`. E06 охватывает `TestNativeChartWorkbook`, `TestRenderRasterChartsWithPagedFormats`, `TestRenderRasterChartsAfterPaginationError` и `TestRenderRasterChartsWithoutChromium`.
- После упрощения полная проверка повторно завершилась с кодом `0`. Линтер для `internal/export/...` с тегом `chromium` также вывел `0 issues`.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): графики в xlsx`.
