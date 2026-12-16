# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: L7.1, L7.2 в архиве. Ponytail full.

## 1. Журнал

- [x] 1.1 OpenAPI `GET lk/runs`, `GET lk/runs/{id}` с двумя проекциями, затем обработчики (D2), фильтры, пагинация, выдача сохранённого периода (D1) и `artifacts: []` (D3). Тесты: чужой preview скрыт; viewer видит только свои; после понижения test/manual — 404; ошибка без SQL. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 2. Интеграция

- [x] 2.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить.
- [x] 2.2 `/security-review` (видимость журнала), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(runs): журнал запусков в ЛК`.
