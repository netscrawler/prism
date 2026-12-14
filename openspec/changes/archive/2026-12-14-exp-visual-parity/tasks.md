# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD` и `task test:chromium`.
> Предусловие: EXP-1, EXP-2 в архиве. Ponytail full.

## 1. Фикстура

- [x] 1.1 `internal/export/testdata/kitchen` (таблицы + layout) и тест полноты по реестру. Проверка: `go test ./internal/export/...`.

## 2. Сравнения

- [x] 2.1 Png против растеризованного pdf (D1, D2), устранение обнаруженных расхождений в рендере при допуске 1 %. Проверка: `task test:chromium`, при провале — путь к diff-картинке.
- [x] 2.2 Xlsx против html: порядок, тексты, заливки, диаграммы, картинки ненативных видов, ширины (D3). Проверка: `task test:chromium`.
- [x] 2.3 Тест, что `internal/export/...` не импортирует `go-wkhtmltopdf` и старый `internal/exporter`. Проверка: `go test ./internal/export/...`.

## 3. Интеграция

- [x] 3.1 Версии chromium, шрифтов и poppler для тестов — в README. Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run` и `task test:chromium`, вывод приложить. E08 закрыт.

## Результаты проверки

- После проверки `code-simplifier` команды `CGO_ENABLED=1 go build ./...`, `CGO_ENABLED=1 go test ./...`, `go tool golangci-lint run` и `task test:chromium` завершились с кодом `0`. Обычный линтер и линтер с тегом `chromium` вывели `0 issues`.
- Повтор E08 без кеша на Chromium Headless Shell 153.0.8010.36, Liberation Sans 2.1.5 и Poppler 26.01.0 подтвердил расхождение PNG и PDF 0,152 % для каждой из семи страниц при допуске 1 %. Из PDF извлекаются все 64 заказа в порядке отчёта.
- Все пять изображений XLSX совпали с вырезками PNG до пикселя. Сверка порядка, текстов, условных заливок, ширин и девяти нативных диаграмм прошла.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `test(export): проверка единого вида форматов`.
