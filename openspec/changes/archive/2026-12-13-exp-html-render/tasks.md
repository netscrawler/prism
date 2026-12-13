# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E1.1–E1.4 в архиве. Ponytail full.

## 1. Markdown

- [x] 1.1 Разборщик ограниченного markdown в `document` (D3). Тесты: пять конструкций; html-теги остаются текстом; ссылка `javascript:` — текст. Проверка: `go test ./internal/export/document/...`.

## 2. Рендер

- [x] 2.1 `internal/export/render/html`: шаблоны страницы, сетки, вкладок на CSS, стили, шрифт (D1, D2). Golden-тест на фикстуре: структура и тексты. Проверка: `go test ./internal/export/render/html/...`.
- [x] 2.2 Блоки table (группы, итоги, раскраска, мини-бар, пометка лимита), metric, text, heading, divider; контейнер графика с `data-block-id`. Тесты: тексты ячеек равны `Cell.Text`; ширины по `w`. Проверка: `go test ./internal/export/render/html/...`.
- [x] 2.3 Защита и самодостаточность (EXP-SEC-01..02), `ScriptHashes` (D4). Тесты: `<script>` и `"` в ячейке, заголовке колонки, `heading` и подстановке выводятся текстом; в html нет внешних `src`/`href`. Проверка: `go test ./internal/export/render/html/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E02 — кроме графиков (E1.6) и CSP-заголовков (E5.2).
- [x] 3.2 `/security-review` (EXP-SEC-04: рендер html), замечания устранены.

## Результаты проверки

- `CGO_ENABLED=1 go build ./...` завершилась с кодом 0.
- `CGO_ENABLED=1 go test ./...` завершилась с кодом 0. Пакеты `export/document` и `export/render/html` прошли тесты, включая проверку экранирования.
- `CGO_ENABLED=1 go tool golangci-lint run` вернул `0 issues`.
- Chromium 139 на фикстуре продаж проверил переключение вкладок, ширину A4 и ширины блоков 224,25 и 448,5 пикселя. Перехват сети зафиксировал 0 внешних запросов.
- Независимое локальное ревью HTML, CSS, ссылок и подстановок CEL завершилось без блокирующих замечаний.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): html-рендер`.
