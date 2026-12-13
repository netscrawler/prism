# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: EXP-1 в архиве. Ponytail full.

## 1. Раскладка

- [x] 1.1 `internal/export/render/xlsx`: базовая сетка 48 колонок, размещение строк и блоков, ширины колонок таблиц (D1, D2). Проверить общую строку и ширины 16 и 32 для блоков `w` 4 и 8, допуск в одну базовую колонку и сохранение пяти колонок таблицы в блоке `w=1`. Проверка: `go test ./internal/export/render/xlsx/...`.

## 2. Блоки

- [x] 2.1 Таблицы с числовыми форматами, заливками, итогами, группами, пометкой лимита; метрики, текст, заголовки, sparkline; кэш стилей; Arial (D3). Тесты: текст ячейки через excelize равен `Cell.Text`; заливка равна цвету документа; мини-бар — data bar со сплошной заливкой. Проверка: `go test ./internal/export/render/xlsx/...`.
- [x] 2.2 Листы данных с `AddTable`, потоковой записью и уникальными именами (D4). Тесты: 30 000 строк без лимита; нет объединённых ячеек; длинное имя таблицы — 31 символ. Проверка: `go test ./internal/export/render/xlsx/...`.

## 3. Интеграция

- [x] 3.1 Формат `xlsx` в `export.Render`. Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E05 закрыт.

## Результаты проверки

- `CGO_ENABLED=1 go build ./...` и `CGO_ENABLED=1 go test ./...` завершились с кодом 0. `go tool golangci-lint run` вернул `0 issues`.
- E05 подтверждён повторным открытием XLSX. Тесты проверили листы отчёта, 30 000 исходных строк в порядке входа при лимите 1 000 в отчёте, автофильтр, заливки, форматы ячеек, сплошной мини-бар и нативный sparkline.
- `EXPORT_CHROMIUM_PATH=/usr/lib64/chromium-browser/headless_shell task test:chromium` завершился с кодом 0.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): xlsx с листом отчёта и листами данных`.
