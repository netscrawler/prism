# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E1.1–E1.3 в архиве. Ponytail full.

## 1. Документ и таблицы

- [x] 1.1 Структура `document.Doc` и `Resolve` с `BlockError` (D1, D2). Тест: ошибка блока даёт путь `/…/blocks/<b>` и не возвращает документ. Проверка: `go test ./internal/export/document/...`.
- [x] 1.2 Таблица: колонки, сортировка, группы, итоги, лимит с пометкой (D3). Тесты: 2500 строк — 1000 показано; итоги групп по всем строкам; нет колонки — `render_failed`. Проверка: `go test ./internal/export/document/...`.
- [x] 1.3 Условное форматирование (перенос `condfmt`), шкала в OKLab, мини-бар (D4). Тесты: порядок правил; ячейка сильнее строки; середина шкалы; `rows` — все строки. Проверка: `go test ./internal/export/document/...`.

## 2. Метрики, графики, текст

- [x] 2.1 Метрика с `compare`, `good`, `spark`; ошибка не одной строки. Тесты по сценариям спеки. Проверка: `go test ./internal/export/document/...`.
- [x] 2.2 Данные графиков по 14 видам, тип оси X, палитра, `chart_too_large`, неподходящий тип колонки. Тесты: по одному виду на фикстуре; 21 серия и 5001 точка — ошибка. Проверка: `go test ./internal/export/document/...`.
- [x] 2.3 Подстановки `${CEL}` в `text`, `heading`, `header`, `footer` с форматированием результата `FormatValue`; ошибка вычисления — `render_failed`. Проверка: `go test ./internal/export/document/...`.

## 3. Интеграция

- [x] 3.1 Фикстуры `internal/export/testdata/fixtures` (таблицы + layout) для следующих изменений. Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): разрешённый документ`.
