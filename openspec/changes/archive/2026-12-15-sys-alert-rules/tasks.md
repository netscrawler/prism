# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: ЛК-5 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение

- [x] 1.1 Миграция `NNN_alert_rules.sql` (D1) в `sqlc.yaml`, `task generate`; связь правило → получатель в `internal/deps`; пометка о ручном накате. Проверка: `go test ./internal/deps/...`.

## 2. Правила

- [x] 2.1 `internal/alert.Process` (D2) на управляемых часах. Тесты S10: `failed` по правилу; подавление в пределах cooldown с метрикой; `recovered` вне cooldown; `test` и `preview` не порождают; без совпавшего правила — запасной путь; ошибка доставки не меняет итог; таймаут 30 секунд. Проверка: `go test ./internal/alert/... ./internal/runlog/...`.
- [x] 2.2 Окончательная ошибка очистки сообщений — всегда административное уведомление. Проверка: `go test ./internal/runlog/...`.
- [x] 2.3 OpenAPI `lk/alert-rules`, обработчики (просмотр — editor/admin, запись — `manage_delivery`), `If-Match`, аудит, фильтры `q`, `enabled`; удаление получателя-цели — 409. Тесты A37. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 3. Интеграция

- [x] 3.1 Метрики (D3) в `docs/metrics.md`. Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S10 и A37 закрыты.
  Проверка на PostgreSQL 16: `go build ./...` и `go test ./...` завершились с кодом `0`, линтер вернул `0 issues.`

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(alert): правила алертов`.
- На существующей БД перед запуском новой версии вручную применить `migrations/init.sql/014_alert_rules.sql`.
