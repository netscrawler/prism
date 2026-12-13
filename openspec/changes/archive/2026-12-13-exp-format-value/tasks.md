# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E1.1 в архиве. Ponytail full.

## 1. Форматы

- [x] 1.1 `format.Spec`, `ExcelNumFmt`, ограничения `scale` и список `date_style` в схеме реестра (D1–D3). Тесты: каждое сочетание даёт ожидаемый код формата; `scale: 0.5` отклоняется схемой. Проверка: `go test ./internal/export/format/... ./internal/export/layout/...`.
- [x] 1.2 `FormatValue` как интерпретатор сгенерированных кодов, локаль ru, `null_text`, часовой пояс (D1, D5, EXP-TBL-05). Табличные тесты по сценариям спеки. Проверка: `go test ./internal/export/format/...`.
- [x] 1.3 Тест эквивалентности с excelize по матрице сочетаний и эталонные строки (D4). Проверка: `go test ./internal/export/format/...`.

## 2. Интеграция

- [x] 2.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E04 закрыт.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): форматирование значений как в Excel`.
