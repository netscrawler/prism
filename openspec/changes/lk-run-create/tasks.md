# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: L7.1 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение

- [ ] 1.1 Миграция `NNN_run_requests.sql` (`idempotency_keys`, индекс одного незавершённого, `dedup_state`) в `sqlc.yaml`, `task generate`; пометка о ручном накате. Проверка: `go build ./...`.

## 2. Принятие запуска

- [ ] 2.1 Снимок (D4) и `dependency_changed` при старте. Тест S08: правка подключения после принятия — `failed/dependency_changed`; правка отчёта не меняет снимок. Проверка: `go test ./internal/runqueue/...`.
- [ ] 2.2 Идемпотентность (D2). Тесты A14 и A28: конкурентные одинаковые запросы — один запуск; другое тело — 409; повтор после правки отчёта — прежний ID; через 24 часа ключ не действует; без ключа — 400. Проверка: `go test ./internal/runqueue/...`.
- [ ] 2.3 Режимы, `report_revision`, `export_nodes`, `nothing_to_deliver` для Telegram, `confirm`, ограничения `run_in_progress`/`production_run_in_progress` (D1, D3); OpenAPI `POST lk/reports/{id}/runs`, затем обработчик и аудит. Тесты по сценариям спеки и A10: запрос запуска архивного отчёта от editor/admin получает 409 `report_archived`. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 3. Исполнение

- [ ] 3.1 Перепроверки перед стартом и доставкой (D5). Тесты A28: понижение до viewer до старта — `cancelled`; выключение во время test не отменяет, архивирование — отменяет; cron отвязан от крона — отмена. Проверка: `go test ./internal/runqueue/... ./internal/orchestrator/...`.
- [ ] 3.2 Evaluation и dedup по режимам (D6), MODIFIED-требования dedup. Тесты A19: web и test не меняют хеш; manual с теми же данными — `skipped/duplicate`; хеш обновляется только при `succeeded`. Проверка: `go test ./internal/orchestrator/...`.
- [ ] 3.3 Бот: получение отчёта через очередь (тип `lk`, ключ из ID обновления), тестовый запуск editor/admin через режим `test`. Проверка: `go test ./internal/tg_bot/...`.
- [ ] 3.4 Снимки незавершённых запусков в `internal/deps` (A11). Тесты: удаление получателя или секрета из снимка ожидающего запуска отклоняется. Проверка: `go test ./internal/deps/...`.

## 4. Интеграция

- [ ] 4.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A28, A14, A11, S08 закрыты; A19 — кроме повторов доставки (L7.5).
- [ ] 4.2 `/security-review` (права при запуске и доставке, идемпотентность), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(runs): создание запусков из ЛК и бота`.
- На БД разработки накатить миграцию вручную.
