## MODIFIED Requirements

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
