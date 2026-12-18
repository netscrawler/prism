# Tasks

## 1. Контракт UI-41 до изменения обработчиков

- [x] 1.1 В `internal/api/http/openapi_contract_test.go` добавить `TestOpenAPI_F02ReportMetadata` с подслучаями `Me` и `Report`. Через HTTP и `validateOpenAPIResponse` проверить viewer/editor/admin, зону отчётов America/New_York при клиенте UTC, доступные активные отчёты с включённым и выключенным live, варианты и порядок выходов. Проверить отсутствие DSL и источника у viewer. Запустить `TZ=UTC CGO_ENABLED=1 go test -count=1 -run '^TestOpenAPI_F02ReportMetadata$' ./internal/api/http` и записать воспроизводимое падение из-за отсутствующих полей до изменения реализации.
- [x] 1.2 Обновить `docs/api/openapi.yaml` (Me, ReportViewer, ReportParameterViewer, примеры) и проверить схемы в `internal/api/http/openapi_contract_test.go`. Отклонять пропуск обязательных полей, пустую зону, TTL 0/1441/null, отсутствие TTL при true, присутствие при false, внутренние поля viewer. Принимать 1 и 1440. Выполнить `CGO_ENABLED=1 go test -count=1 -run 'TestOpenAPI_(F02Schemas|ContractExamples|MatchesRoutes)' ./internal/api/http` и убедиться, что проверены все три теста.
- [x] 1.3 Согласовать `docs/api/requirements.md` (API-USR-06, API-JOB-13/15), `docs/system/requirements.md` (SYS-PAR-01), `docs/export/requirements.md` (EXP-LIVE-01/03) с UI-41. В `docs/ui/api.md` связать профиль и детали отчёта с UI-41/U41 и учесть общий Me у входа и смены пароля. Сверить множества метод + путь с OpenAPI, ожидается 112 операций без добавлений и потерь.

## 2. Зона в профиле

- [x] 2.1 Передать `cfg.ReportTimezone` из `newWebDeps` в `internal/app/module_http.go` через `NewAuthHandler` и `dto.Me` до `MeResponse` в `internal/api/http/dto/dto.go`. Обновить вызовы в `internal/api/http/handlers/auth_{login,sessions,password}.go` и тестовые конструкторы в `handlers/auth_{login,sessions,password,tokens}_test.go`, `internal/api/http/{server,password_gate,telegram_link}_test.go`. Проверить зону, cookie/CSRF, Bearer с null, режим смены пароля, no-store и 401 без входа. Выполнить `CGO_ENABLED=1 go test -count=1 -run 'TestOpenAPI_F02ReportMetadata/Me|TestLogin_Success|TestMe|TestChangePassword_Success|TestServer_MeWithoutCookie|TestLoadReportTimezone' ./internal/api/http/... ./internal/config ./internal/app`, ожидается PASS.

## 3. Безопасные детали отчёта

- [x] 3.1 В `internal/api/http/handlers/report_dto.go` расширить `reportViewer`, `reportParameterViewer` и `reportViewerFrom` по design.md. В `internal/api/http/handlers/reports_test.go` проверить точный JSON, live без TTL (10), явный TTL, отсутствие live и выключенный live с TTL в DSL, варианты с options_from, enum и без источника, порядок нескольких выходов, отсутствие внутренних свойств и значений. У editor/admin сверить DSL, ETag и эквивалентные признаки. Повторить команду из 1.1 и `CGO_ENABLED=1 go test -count=1 -run 'TestReportDetail|TestRoutes_RoleMatrix' ./internal/api/http/...`, ожидается PASS.
- [x] 3.2 Подтвердить по HTTP 401 без входа, одинаковый 404 для скрытого и неизвестного ID, неизменную краткую выдачу и отсутствие запусков view/options при чтении. В `internal/api/http/dashboard_postgres_test.go` проверить пустой список версий допустимого HTML-выхода. Выполнить `CGO_ENABLED=1 go test -count=1 -v -run 'TestOpenAPI_F02ReportMetadata|TestPostgresDashboardVersions' ./internal/api/http`, ожидается PASS без пропусков.

## 4. Приёмка U41

- [x] 4.1 На тестовой PostgreSQL 9.6 проверить версию, задать `SBOT_TEST_DATABASE_URL` и `PG_COLLECTOR_TEST_DSN` из защищённой среды. Выполнить H — `CGO_ENABLED=1 go test -count=1 ./internal/api/http/... ./internal/service/... ./internal/pipeline/...`. Выполнить G — `export CGO_ENABLED=1`, затем `go build ./... && go test ./... && go tool golangci-lint run`. Выполнить W — `npm --prefix frontend ci && npm --prefix frontend run check && npm --prefix frontend test && npm --prefix frontend run build`. Требуются нулевые коды и отсутствие пропусков обязательных проверок.
- [x] 4.2 Проверить безопасность (SR) проекций, прав по ID, логов и отсутствия побочных запусков. Провести независимое ревью по плану, ТЗ, U41 и дельтам, затем code-simplifier на изменённых файлах. Устранить замечания, повторить ревью и проверки 4.1. Выполнить `openspec validate ui-report-metadata --strict` и `git diff --check`. Сохранить здесь обезличенные доказательства U41 по ролям, зоне, режимам и источникам, результаты SR и ограничения. Отдельно указать оставшуюся проверку сети при открытии формы в F09.

## Workflow follow-up

- После проверки дифа и задач архивировать `ui-report-metadata` с синхронизацией обеих спецификаций. Выполнить `openspec validate --all --strict` и `git diff --check`, закоммитить только F02 с архивом и specs. Миграций и генерации sqlc нет.

## Доказательства U41

- Целевой HTTP-тест на PostgreSQL 9.6.24 с `TZ=UTC` до реализации завершился с кодом 1. Во всех трёх ролях отсутствовал `report_timezone`. У viewer отсутствовали `live_enabled`, `has_options` и эффективный TTL включённого режима. Полные проекции editor и admin прошли уже в исходном прогоне.
- После реализации `TestOpenAPI_F02ReportMetadata` и `TestPostgresDashboardVersions` прошли без пропусков. Зона `America/New_York` совпала у всех ролей, исходный DSL и ETag сверены у editor и admin. Для viewer проверены TTL 10 при пропущенном значении, отсутствие TTL при выключенном live, три вида параметров и порядок PDF/HTML. HTTP-проверки охватывают 401, одинаковый 404 скрытого и неизвестного отчётов, `Cache-Control: no-store`, краткий каталог и пустой список версий HTML. После чтений таблица запусков осталась пустой.
- Примеры OpenAPI и проверки схем F02 прошли. Совпали все 112 пар метод и путь в OpenAPI и матрице UI. Схема отклоняет пропущенные признаки и TTL вне диапазона, а также внутренние поля проекции.
- Проверка SR охватила права и скрытые ID, безопасный список полей viewer, полные ответы editor/admin, CSRF, кеширование и журналирование. Независимое ревью `gpt-6.3-astra` (high) выявило неполные DSL-фикстуры. В тест добавлены валидные макеты с контрольными значениями, валидация DSL и общий контроль `no-store`. После упрощения проверки состава параметров повторное ревью подтвердило покрытие и результат SR.
- Итоговые G и H на PostgreSQL 9.6.24 завершились с кодом 0. Сборка Go прошла, полный прогон дал 2602 успешных теста без пропусков, линтер сообщил `0 issues`. В отдельном прогоне H прошли 1214 тестов без пропусков. В W прошли типизация, линтер, 11 тестов и сборка фронтенда из локального npm-кэша.
- В F09 остаётся браузерная проверка отсутствия запроса вариантов при открытии формы параметров. В F02 отсутствие вычислений подтверждено серверным HTTP-тестом чтения.
