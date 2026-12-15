# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: ЛК-1…ЛК-3, SYS-1…SYS-3 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Доступ

- [x] 1.1 Миграция `010_report_access.sql` (D1) в `sqlc.yaml`, запросы с предикатом видимости, `task generate`; удаление группы снимает её с отчётов; пометка о ручном накате. Тест на `pgxmock`: удаление группы удаляет связи. Проверка: `go test ./internal/store/...`.
- [x] 1.2 `auth.Visible` для отчётов. Тесты: чужая группа — 404; `all=true` и неактивный — 404 для viewer; editor видит всё. Проверка: `go test ./internal/auth/... ./internal/store/...`.

## 2. Маршруты

- [x] 2.1 OpenAPI `GET lk/reports` и `GET lk/reports/{id}` с двумя проекциями, затем обработчики (D2, D3), `ETag`. Тесты: `total` после видимости; архивные по умолчанию скрыты; проекция viewer без `dsl` и `layout`, с параметрами и выходами. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A08 — в части видимости и проекции; остаток — L4.2.
- [x] 3.2 `/security-review` (видимость отчётов — граница авторизации), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(lk): чтение отчётов по ролям`.
- На существующей БД разработки вручную применить `migrations/init.sql/010_report_access.sql`.
