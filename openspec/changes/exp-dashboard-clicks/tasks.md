# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`; для задач с браузером — `task test:chromium`.
> Предусловие: E6.1, E6.2 в архиве. Ponytail full.

## 1. Html

- [ ] 1.1 `init.js`: клики по строкам и точкам, `postMessage` только с `block_id` и `row_index` (D1); атрибуты строк в рендере; хеш скрипта обновлён. Тест под тегом: клик по третьей строке даёт сообщение с `row_index: 2`. Проверка: `task test:chromium`.
- [ ] 1.2 Ссылки `url` в pdf для строк таблиц и точек графиков (D3). Тест: в pdf есть аннотации ссылок с подставленным ключом строки для таблицы и для точки графика. Проверка: `task test:chromium`.

## 2. Сервер

- [ ] 2.1 OpenAPI `POST dashboards/{node_id}/click`, затем обработчик (D2). Тесты E15: `filter` подставляет значение; `open_report` на недоступный — 404; подменённый `block_id` и значение не действуют; строка вне показанных — 404; клик в версии берёт действие и значение из её карты после удаления записи запуска. Проверка: `go test ./internal/api/http/...` и контрактный тест.
- [ ] 2.2 Проверка `on_click` при сохранении: цель `open_report` и её параметры, тип поля для `filter`. Тест: неизвестный параметр цели — 422; `url` не http/https — 422. Проверка: `go test ./internal/service/...`.

## 3. Интеграция

- [ ] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run` и `task test:chromium`, вывод приложить. E15 закрыт.
- [ ] 3.2 `/security-review` (EXP-SEC-04: обработка кликов), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): клики в дашборде`.
