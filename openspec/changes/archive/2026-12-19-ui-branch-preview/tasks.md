# Tasks

## 1. Контракт и приём ветки

- [x] 1.1 В `internal/api/http/run_preview_postgres_test.go` добавить тест F18 для источника без выхода рядом с неполным узлом. На PostgreSQL 9.6 выполнить `CGO_ENABLED=1 go test -count=1 -v ./internal/api/http -run F18` и зафиксировать падение из-за отсутствия branch, исключив пропуск и ошибку стенда.
- [x] 1.2 В `internal/dsl/graph.go`, `internal/dsl/validate.go` и модуле DSL выделить ветку, сохранить исходные индексы и правила проверки. Тестами `go test ./internal/dsl/...` проверить версию, лимиты до отбора, дубли ID, отсутствие цели, ошибки предков, циклы, таблицы, layout, внутренний и внешний options_from, неизменность полного validate.
- [x] 1.3 В `internal/api/http/handlers/run_preview.go` и `internal/runqueue/idempotency.go` принять только явный branch либо отсутствие поля. В `internal/service/run_preview.go`, `internal/store/report_validation.go` и при необходимости `internal/store/run_snapshot.go` проверить ссылки и передать снимку только отобранный DSL. Повторить 1.1 до PASS. Тестами `go test ./internal/runqueue/... ./internal/store/...` подтвердить совместимость старых отпечатков и снимков.
- [x] 1.4 Расширить тесты U43 в `internal/api/http/run_preview_postgres_test.go`. Проверить отказ viewer, недопустимый scope, повторы и конфликт в обе стороны, общий лимит preview, приватность, аудит, TTL, исходные пути ошибок ссылок, параметры с ручным вводом и умолчанием, отсутствие посторонних узлов и побочных эффектов, строгий preview, validate и запись. Повторить проверку F18 из 1.1 без пропусков.

## 2. Артефакт и API

- [x] 2.1 В `internal/pipeline/preview.go` и по необходимости `internal/pipeline/report.go`, `internal/export/render/html/render.go` передать с HTML хеши только скриптов рендера. В `internal/pipeline/preview_test.go` проверить схему таблиц, число строк, предел 100, отсутствие служебных данных и доверенной политики для произвольных скриптов и боевых кликов. Выполнить `CGO_ENABLED=1 go test -count=1 ./internal/pipeline/...`.
- [x] 2.2 Согласовать API-RUN-07 в `docs/api/requirements.md`, `docs/api/openapi.yaml` и матрицу `docs/ui/api.md` с UI-43. Описать scope и JSON артефакта с данными CSP, сохранив operationId и ответ 202. Выполнить `npm --prefix frontend run generate`, затем из `frontend/` запустить `npm run lint:fix && npm run check`. Проверить диф и соответствие типов контракту.

## 3. Приёмка F18

- [x] 3.1 Выполнить H и R с `CGO_ENABLED=1` и тестовыми `PRISM_TEST_DATABASE_URL`, `PRISM_PG_COLLECTOR_TEST_DSN` на PostgreSQL 9.6. Проверить `go test -count=1 ./internal/api/http/... ./internal/service/... ./internal/pipeline/...`, `task test:chromium` и `go test -count=1 ./internal/export/...` без пропусков обязательных сценариев.
- [x] 3.2 Выполнить SR, независимое ревью по плану и требованиям, code-simplifier и ponytail-review. Исправить замечания, повторить ревью и затронутые проверки. Записать доказательства U43 и SR здесь и отметить подтверждённые пункты F18 в `docs/superpowers/plans/2026-12-18-ui.md`. Изменённых экранов для U39 нет.
- [x] 3.3 Проверить G и W после правок. При `CGO_ENABLED=1` выполнить `go build ./... && go test ./... && go tool golangci-lint run`. В `frontend/` выполнить `npm ci && npm run lint:fix && npm run check && npm test && npm run build`. Проверить `openspec validate ui-branch-preview --strict` и `git diff --check`. Ожидается код 0. Миграций нет.

## Workflow follow-up

- После приёмки синхронизировать три спецификации, архивировать изменение, выполнить `openspec validate --all --strict` и `git diff --check`, создать локальный коммит F18.

## Доказательства U43 и проверка безопасности

- В первом прогоне TestF18BranchPreview на PostgreSQL 9.6.24 получил 400 unknown_field для scope вместо 202. После реализации TestF18BranchPreview и TestPostgresPreviewAdmissionAndArtifact прошли с исполнителем и чтением артефакта. Без scope неполный отчёт отклонён, validate и создание также возвращают 422.
- В снимке остался только источник pg с одним подключением. Независимый src.http с properties=null не исполняется. Источник вариантов вне ветки не требуется для ручного amount и умолчания label. Проверены отсутствие обязательного значения, неверный тип и нарушение минимума. TestPreviewBranch проверяет транзитивный отбор, порядок и сохранение целого больше 2⁵³.
- Валидация до очереди охватывает общий размер тела, версию, размер x-ui, неизвестные поля корня, ID и наличие цели. Отдельного предела числа узлов действующая схема не задаёт. Ограничения входов компонентов и исполнения сохраняются. Проверены цикл, отсутствующий вход, конфликт таблиц, layout, несовместимое подключение и ссылка на тот же отчёт. Ошибки цикла и подключения ссылаются на исходные индексы 2 и 1.
- TestPreviewFingerprint фиксирует прежний SHA-256 запроса без scope. При смене режима в обе стороны или правке независимого узла с тем же ключом получен idempotency_conflict. Отдельный ключ при занятой очереди даёт run_in_progress. Проверены отказ viewer, недоступность чужого запуска и файла, единственный аудит, отсутствие реквизитов и _params, срок в час, очистка и отсутствие записей dedup и доставки.
- TestPreviewTrustsOnlyChartScripts проверяет SHA-256 ECharts и ChartInit, исключение обработчика кликов из разрешений, экранирование разметки и различие null и пустой строки. F26 должен применить sandbox и CSP, отсутствие script_hashes запрещает все скрипты. Изменений экранов нет.
- Клиент скачивает все артефакты как Blob. Прямое добавление application/json рядом с */* заставило генератор заменить тип всех файлов на PreviewArtifact. Схема содержимого связана через x-preview-schema и описание ответа. После генерации проверены Blob | File, PreviewArtifact и необязательный scope.
- По итогам code-simplifier и ponytail-review упрощён пересчёт индексов, подстановка имени перенесена в рендер для корректной проверки same_report. По независимому ревью добавлены отказ при неизвестных полях корня DSL и коды ошибок ID в OpenAPI.
- Дополнительная проверка различает неизвестное поле /dsl/node_id и отсутствие цели /node_id. Повторное независимое ревью F18 и SR завершилось без замечаний.
- H прошёл на PostgreSQL 9.6.24 с обоими тестовыми DSN, 1231 тест и подтест без пропусков. R прошёл с реальным Chromium через PRISM_EXPORT_CHROMIUM_PATH и отдельно без тега chromium. При первом параллельном запуске TestRunNodeTimeout не успел открыть DuckDB. Повтор с ограничением параллелизма прошёл.
- W прошёл с npm ci из локального кеша, генерацией, lint:fix, check, 198 тестами Vitest и проверкой production-сборки.
- G прошёл с CGO_ENABLED=1, -p=3 и -parallel=2. Сборка успешна, 2648 тестов и подтестов без пропусков, golangci-lint сообщил 0 issues. После уточнения пути node_id повторены сборка и весь набор H.
