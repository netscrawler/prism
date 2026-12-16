## MODIFIED Requirements

### Requirement: Метрики публичного HTTP API
`/metrics` SHALL отдавать `sbot_http_requests_total{route,code}` и `sbot_http_request_duration_seconds{route}`, где `route` — шаблон маршрута, без значений параметров пути. Запросы, не совпавшие ни с одним маршрутом, MAY не учитываться.

#### Scenario: Запрос отчёта по ссылке
- **WHEN** клиент получил ответ 200 по действующей публичной ссылке
- **THEN** `sbot_http_requests_total{route="GET /api/v1/public/report/{token}",code="200"}` увеличился на 1
