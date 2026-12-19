# Tasks

## 1. Контракт U42 до обработчиков

- [x] 1.1 В `internal/api/http/editor_contracts_test.go` проверить через HTTP все компоненты и выходы, включая несколько таблиц Lua, все пары блоков и форматов (отдельно text и CSV), палитру и стили, все восемь схем подключений и вложенные секреты. Проверить admin, editor, viewer, отсутствие настроенных адресов и значений, сохранность прежних полей. Запустить `CGO_ENABLED=1 go test -count=1 ./internal/api/http -run 'TestEditor'` и зафиксировать падение из-за отсутствующих метаданных.
- [x] 1.2 Обновить `docs/api/openapi.yaml`, API-DICT и API-CMP в `docs/api/requirements.md`, обе строки `docs/ui/api.md` для UI-42 и U42. Сохранить пути и operationId. Выполнить `npm --prefix frontend ci`, `npm --prefix frontend run generate`, сверить типы в `frontend/src/shared/api/generated/` с обязательностью полей, затем `npm --prefix frontend run lint:fix && npm --prefix frontend run check`. Ожидается успех без ручных правок генерации.

## 2. Серверные реестры

- [x] 2.1 В `internal/api/http/handlers/editor_contracts.go` дополнить `buildComponentCatalog` правилом выходов из `internal/component/registry.go`. Проверить все варианты по DSL и отказы viewer через `CGO_ENABLED=1 go test -count=1 ./internal/api/http -run 'TestEditorComponents'`.
- [x] 2.2 В `internal/export/layout/registry.go` и `internal/connection/kinds.go` предоставить данные из действующих реестров. В `Dictionaries` вернуть совместимость, палитру и стили, схемы подключений включать только для admin. Проверить обе формы ответа по OpenAPI и смену роли на одном обработчике. Повторить команду 1.1 до PASS. Миграций и запросов свойств подключений нет.

## 3. Проверка изменения

- [x] 3.1 Выполнить H на тестовой PostgreSQL 9.6 с `PRISM_TEST_DATABASE_URL` и `PRISM_PG_COLLECTOR_TEST_DSN`. Команда `CGO_ENABLED=1 go test -count=1 ./internal/api/http/... ./internal/service/... ./internal/pipeline/...` должна пройти без пропуска обязательных проверок. Записать доказательства U42.
- [x] 3.2 Провести SR по разграничению ролей и защите значений, code-simplifier, ponytail-review и независимое ревью по документации. Зафиксировать результаты, устранить замечания, повторить ревью и проверки после правок.
- [x] 3.3 Выполнить G (`export CGO_ENABLED=1`, затем `go build ./... && go test ./... && go tool golangci-lint run`) и W (`npm --prefix frontend ci && npm --prefix frontend run lint:fix && npm --prefix frontend run check && npm --prefix frontend test && npm --prefix frontend run build`). Сверить диф, `openspec validate ui-editor-contracts --strict` и `git diff --check`. Зафиксировать результаты и ограничения.

## Workflow follow-up

- После успешных проверок архивировать F17 с синхронизацией обеих спецификаций, выполнить `openspec validate --all --strict` и `git diff --check`. Включить в локальный коммит только F17.

## Доказательства U42

- До правок OpenAPI и сервера TestEditorComponents не нашёл outputs, TestEditorDictionaries не прочитал block_formats. При первой проверке нового ответа OpenAPI отклонил имена полей палитры и стилей с прописной буквы. Исправили JSON-теги и повторили проверку.
- TestEditorComponents сравнивает правила всех 12 компонентов с реестром, отдельно проверяет для xf.lua переменное число таблиц и объявление через properties.outputs. TestValidateOptionTable в internal/dsl/parameters_test.go проверяет выбор из двух выходов selected и others. TestRunLuaMultipleTables в internal/pipeline/checks_test.go исполняет Lua и использует обе таблицы top и rest в SQL.
- TestEditorDictionaries сверяет шесть блоков и форматы, включая CSV и text, порядок и значения 16 цветов, четыре стиля и восемь схем. В пустом списке подключений admin видит определения, включая postgres.dsn, postgres.read_only и prometheus.basic_auth.password. При смене роли на editor поле connection_schemas отсутствует. Для viewer обе операции дают 403.
- SR. Доступ ограничивает PermEditorContractsRead. Обработчик проверяет текущую роль для каждого ответа, читает только имена и виды подключений. Схемы формируются из типов. TestPostgresCreatesFirstConnection сохраняет тестовое подключение Grafana и проверяет отсутствие его URL и токена в справочниках администратора на PostgreSQL 9.6.24.
- Визуальных изменений нет. Сгенерированный клиент различает три варианта outputs и допускает отсутствие connection_schemas и x-secret. Эталон docs/ui/reference.html открыт в Chromium.
- H на временной PostgreSQL 9.6.24 с обоими тестовыми DSN после исправления тегов прошёл, 1 229 тестов и подтестов, пропусков нет.
- W прошёл. npm ci из локального кеша, генерация Hey API, lint:fix, check, 198 тестов Vitest в 19 файлах и build с проверкой бандла. Сгенерированные файлы вручную не менялись.
- Code-simplifier и ponytail-review выполнены. Упростили чтение роли, дополнили доказательства двумя тестами Lua. Независимое повторное ревью по плану, документации и OpenSpec прошло без замечаний.
- G на итоговом коде с CGO_ENABLED=1 и GOFLAGS=-p=2 прошёл. Сборка успешна, go test -json ./... дал 2 642 успешных теста и подтеста без пропусков, go tool golangci-lint run выдал 0 issues. Строгая валидация изменения и git diff --check прошли.
