# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: S1.1, S1.2 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Проверки по видам

- [x] 1.1 `Test` для каждого вида (D1) и классификация ошибок (D2). Тесты на `httptest`-сервере: успех; неверный токен — `auth_failed`; редирект на другой хост — `redirect_rejected`; самоподписанный TLS — `tls_failed`; таймаут 10 секунд на управляемом контексте — `timeout`; тело ответа не попадает в ошибку. Проверка: `go test ./internal/connection/...`.

## 2. Маршруты

- [x] 2.1 OpenAPI `connections/{id}/test` и `connections/test`, затем обработчики (только admin), лимит 10/мин (D4), аудит, проверка тела несохранённого подключения (D3). Тесты: editor — 403; 11-я проверка — 429 с `Retry-After`; revision не меняется; аудит без секретов. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S03 и A34 закрыты.
- [x] 3.2 `/security-review` (сетевые запросы по вводу admin), замечания устранены.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(connection): проверка соединения`.
