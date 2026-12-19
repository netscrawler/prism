# Tasks

## 1. Контракт U44

- [x] 1.1 Добавить `TestViewStatusDoesNotEnqueue` в `internal/api/http/view_status_postgres_test.go`. Две учётки разделяют live и options, каждая получает свой wait_id без чужого run_id. Проверить 202 и оба вида 200, no_data, ошибки, вытеснение, смену ревизии, истечение, чужой идентификатор и потерю доступа. Сравнить число view до и после повторных чтений, в том числе после вытеснения. На PostgreSQL 9.6 получить падение `CGO_ENABLED=1 go test -count=1 -run TestViewStatusDoesNotEnqueue -v ./internal/api/http` именно из-за отсутствующего поведения.
- [x] 1.2 До обработчика добавить контрактный тест в `internal/api/http`, обновить `docs/api/openapi.yaml`, `docs/api/requirements.md` и `docs/ui/api.md`. Проверить обязательный wait_id на 202, X-View-Wait, формы 200, коды ошибок и уникальный operationId для 113-й операции. Выполнить `npm --prefix frontend run generate` и `npm --prefix frontend run check`, исключить расхождения SDK.

## 2. Сервер

- [x] 2.1 В `internal/service/run_live.go`, `run_options.go` и обработчиках `internal/api/http/handlers/dashboard_live.go`, `parameter_options.go` передать на 202 непрозрачный идентификатор для PendingRun. Тестами проверить привязку к учётке и отчёту, подмену, готовые ответы, прежние ссылки, сохранение CSRF и ограничения run_id.
- [x] 2.2 Добавить чтение в `internal/db/queries/live_results.sql`, выполнить `task generate`. В `internal/service` отдельно от admitView реализовать чтение статуса с проверкой доступа, ревизии, отмены и сроков. В `internal/api/http/report_write_routes.go` зарегистрировать обработчик через registerReportReadRoutes. Повторить тест 1.1 до PASS, проверить 404/409/410, no-store и отсутствие изменений очереди.

## 3. Проверка

- [x] 3.1 Подтвердить версию PostgreSQL 9.6 и наличие PRISM_TEST_DATABASE_URL и PRISM_PG_COLLECTOR_TEST_DSN без вывода секретов. Выполнить H с `CGO_ENABLED=1 go test -count=1 ./internal/api/http/... ./internal/service/... ./internal/pipeline/...`. Записать доказательства U44 без пропусков и результат SR по доступу, утечкам и отсутствию побочных эффектов.
- [x] 3.2 Провести code-simplifier, ponytail-review и независимую сверку с планом и требованиями. Исправить замечания и повторить ревью и затронутые проверки. Подтвердить G с `export CGO_ENABLED=1` и `go build ./... && go test ./... && go tool golangci-lint run`, W с `npm --prefix frontend ci && npm --prefix frontend run check && npm --prefix frontend test && npm --prefix frontend run build`, а также `openspec validate ui-view-status --strict` и `git diff --check`. Зафиксировать результаты и ограничения.

## Workflow follow-up

- После проверки синхронизировать спецификации, архивировать изменение, выполнить `openspec validate --all --strict` и `git diff --check`. Создать отдельный локальный коммит F08.

## Доказательства F08

- На исходной реализации TestViewStatusDoesNotEnqueue получил 202 без wait_id и упал на проверке непустого значения. TestOpenAPI_ViewStatus не нашёл getViewStatus.
- PostgreSQL 9.6.24 в отдельном временном контейнере. PRISM_TEST_DATABASE_URL и PRISM_PG_COLLECTOR_TEST_DSN указывают на разные тестовые БД. Миграций нет. Выполнены task generate и npm --prefix frontend run generate.
- Множества пар метод + путь в OpenAPI и docs/ui/api.md совпали. Всего 113 операций на 77 путях. W прошла с npm ci по lock-файлу, проверкой SDK, TypeScript, ESLint, Prettier, 129 тестами Vitest и production-сборкой. Экраны не менялись. Подключение ожидания в интерфейсе относится к F09 и F13.
- H на PostgreSQL 9.6.24 прошла без пропусков. TestViewStatusDoesNotEnqueue прошёл за 33,41 с. Две учётки разделили один live и один расчёт вариантов с реальным ожиданием 30 с. Проверены 202, готовые HTML-ссылка, no_data и JSON вариантов, неизменное число заданий при повторных чтениях, 409 при ошибке, вытеснении queued и running и смене ревизии, 410 до очистки и 404 после неё.
- SR. Доступ проверяется через PermReportsRead и visibleReportForView, шифротекст связан с учёткой и отчётом, расчёт выбран по уникальному run_id. У второго зрителя нет чужого run_id. Чужой, повреждённый или повторённый заголовок, другой отчёт и отзыв доступа дают 404. Статус не обращается к admitView и журналу, ответы no-store. Журнал HTTP не пишет заголовок и тело защищённых операций. Старт вариантов сохранил CSRF. После перезапуска ожидания теряются.
- После code-simplifier и ponytail-review переиспользованы функции формирования ответа live и потоковой отдачи вариантов. Независимое ревью выявило два случая. У продолжающегося расчёта истёкший резерв приводил к 410 вместо 202. При утрате файла вариантов с метаданными требуется 410 result_unavailable. Оба исправления покрыты проверками, повторное ревью без замечаний.
- G с CGO_ENABLED=1 и GOFLAGS=-p=2. Во время регенерации sqlc один промежуточный прогон видел старую структуру, при пересечении проверок TestPostgresInterruptedLuaRunsReleaseWorkerSlot превысил 25 с. На итоговых файлах go build ./... и go test -json ./... прошли, включая этот тест без изменения таймаута. 2637 тестов и подтестов, пропусков нет. go tool golangci-lint run --fix=false --allow-serial-runners выдал 0 issues. В H с -count=1 прошли 1229 тестов и подтестов.
