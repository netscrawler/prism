# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E5.1 в архиве. Ponytail full.

## 1. Отдача html

- [x] 1.1 `httplib.WriteDashboard` (D1). Тест: все заголовки EXP-DSH-08 с хешами версии. Проверка: `go test ./internal/pkg/httplib/...`.
- [x] 1.2 Тест под тегом `chromium`: страница с html версии во фрейме `sandbox="allow-scripts"` — графики работают, скрипт с чужим хешем не исполняется, внешних запросов нет (E02). Проверка: `task test:chromium`.

## 2. Маршруты

- [x] 2.1 OpenAPI `dashboards/{node_id}/versions` и `versions/{run_id}`, затем обработчики (D2). Тесты E11 и A38: viewer видит версию системного запуска, но не журнал; без доступа — 404; маршрута шаблонов нет. Проверка: `go test ./internal/api/http/...` и контрактный тест.
- [x] 2.2 Публичная ветка дашборда (D3). Тесты E12: последняя версия на значениях по умолчанию без запуска и без обращения к источникам; свежая manual-версия с другими параметрами не отдаётся; без версий — 404 `no_version`; заголовки дашборда; отчёт без html — генерация L7.7. Проверка: `go test ./internal/api/http/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run` и `task test:chromium`, вывод приложить. E02, E11, E12, A38 закрыты.
- [x] 3.2 `/security-review` (изоляция html дашборда), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(lk): просмотр версий дашборда и публичная ссылка`.
