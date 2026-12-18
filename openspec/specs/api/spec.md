# api Specification

## Purpose

Общий контракт HTTP API личного кабинета: адреса, формат ошибок, request_id, приём JSON, пагинация и машиночитаемое описание в OpenAPI, на которые опираются все маршруты входа, ресурсов и публичного API.

## Requirements

### Requirement: Префиксы и включение ЛК
Ресурсы API SHALL жить непосредственно под `/api/v1/…`, а операции входа и сессий — под `/api/v1/auth/…`. При `web.enabled=false` ресурсы и маршруты входа MUST отвечать 404, а публичный API, OpenAPI, cron, бот и очистка MUST работать как обычно. Флаг меняется только конфигом с рестартом.

#### Scenario: ЛК выключен
- **WHEN** `web.enabled=false` и клиент вызывает `GET /api/v1/reports` или `GET /api/v1/auth/me`
- **THEN** ответ 404, а публичный маршрут и OpenAPI остаются доступны

#### Scenario: Запрос по старому адресу
- **WHEN** клиент вызывает `GET /api/v1/lk/reports`
- **THEN** ответ 404 в JSON с `Cache-Control: no-store` и `X-Request-ID`

### Requirement: Единый формат ошибки
Любая ошибка ресурсов, входа и публичного API SHALL иметь тело `{code,message,error,request_id,fields?}`: `code` — HTTP-код числом, `message` — безопасный текст по-английски, `error` — стабильный snake_case-код, `request_id` — идентификатор запроса. SQL, учётные данные и стек MUST NOT попадать в `message`.

#### Scenario: Неизвестный маршрут ЛК
- **WHEN** клиент вызывает несуществующий `GET /api/v1/nope`
- **THEN** ответ 404 с `error:"not_found"` и непустым `request_id`, совпадающим с заголовком `X-Request-ID`

#### Scenario: Ошибка публичного API
- **WHEN** публичная ссылка не найдена
- **THEN** тело содержит `code`, `message`, `error` и `request_id`

### Requirement: Request ID
Сервер SHALL присваивать каждому запросу request_id, возвращать его в `X-Request-ID` и писать в логи запроса. Входной `X-Request-ID` MAY использоваться только если он проходит проверку формата (ASCII, длина до 128); иначе сервер генерирует свой.

#### Scenario: Подменённый request id
- **WHEN** клиент присылает `X-Request-ID` с переводом строки
- **THEN** сервер игнорирует его и возвращает сгенерированный идентификатор

### Requirement: Приём JSON
Тело запроса SHALL быть JSON в UTF-8 с `Content-Type: application/json`. Неизвестный Content-Type MUST давать 415, некорректный JSON и повторяющиеся ключи — 400, неизвестные поля — 400, тело больше `http.max_body_bytes` — 413. Запрос без тела не требует Content-Type.

#### Scenario: Повторяющийся ключ
- **WHEN** тело `{"name":"a","name":"b"}`
- **THEN** ответ 400 с `error:"invalid_json"`

#### Scenario: Слишком большое тело
- **WHEN** тело больше `http.max_body_bytes`
- **THEN** ответ 413 с `error:"body_too_large"`

### Requirement: Пагинация списков
Списки SHALL принимать `limit` (1–200, по умолчанию 50) и `offset` (≥0) и отвечать `{items,total}`. Некорректные значения MUST давать 400. Пустой результат — `{items:[],total:0}`. Неизвестный параметр фильтра MUST давать 400. `q` — подстрока до 200 символов без учёта регистра, трактуется как данные.

#### Scenario: Лимит вне диапазона
- **WHEN** `GET` списка с `limit=500`
- **THEN** ответ 400 с `error:"invalid_pagination"`

### Requirement: Кэширование ответов
Ответы ресурсов и маршрутов входа SHALL содержать `Cache-Control: no-store`. Условные GET и 304 MUST NOT поддерживаться.

#### Scenario: Ответ ЛК
- **WHEN** любой успешный или ошибочный ответ `/api/v1/reports`
- **THEN** в нём есть `Cache-Control: no-store`

### Requirement: Описание в OpenAPI
Файл `docs/api/openapi.yaml` (OpenAPI 3.1) SHALL описывать все бизнес-маршруты под `/api/v1/`, включая вход и публичные ссылки и отдаваться по `GET /api/v1/openapi.yaml` без авторизации. Набор маршрутов и методов, зарегистрированных в сервере, MUST совпадать с OpenAPI; health, metrics и раздача OpenAPI исключены из сверки.

#### Scenario: Маршрут без описания
- **WHEN** в сервере зарегистрирован бизнес-маршрут, которого нет в OpenAPI
- **THEN** контрактный тест падает с именем маршрута

#### Scenario: Получение описания
- **WHEN** анонимный клиент вызывает `GET /api/v1/openapi.yaml`
- **THEN** ответ 200 с YAML документа

### Requirement: Имена операций OpenAPI
У каждой HTTP-операции в `docs/api/openapi.yaml`, включая получение самой спецификации и публичную выдачу, SHALL быть непустой уникальный `operationId`. Имя опубликованной операции MUST оставаться стабильным при обновлении описания и повторной генерации клиента.

#### Scenario: Проверка полноты и уникальности
- **WHEN** у операции отсутствует имя, оно пустое или уже используется другой операцией
- **THEN** контрактная проверка отклоняет описание и указывает затронутые метод и путь

#### Scenario: Имена операций отчёта
- **WHEN** по спецификации генерируют клиент
- **THEN** GET и PUT `/api/v1/reports/{id}` называются `getReport` и `saveReport`, а POST `/api/v1/runs/preview` — `previewRun`
