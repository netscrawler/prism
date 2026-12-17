# dashboard-access Specification

## Purpose

Просмотр дашборда и его истории в личном кабинете: версии видны всем, у кого есть доступ к отчёту, а html отдаётся в изолированном виде, чтобы скрипты дашборда не могли выйти за пределы своей страницы.

## Requirements

### Requirement: Список и содержимое версий
`GET …/dashboards/{node_id}/versions` SHALL возвращать версии `{run_id, created_at, period, params}`, а `GET …/versions/{run_id}` — html версии. Доступ — каждому с доступом к отчёту, включая viewer, в том числе к версиям чужих и системных запусков, без журнала этих запусков. Без доступа к отчёту — 404.

#### Scenario: Viewer и версия cron
- **WHEN** viewer с доступом к отчёту открывает версию cron-запуска
- **THEN** html отдаётся, а `GET /api/v1/runs/{run_id}` этого запуска — 404

#### Scenario: Без доступа
- **WHEN** viewer без доступа к отчёту запрашивает список версий
- **THEN** ответ 404

### Requirement: Заголовки html дашборда
Html дашборда и версий SHALL отдаваться с `Content-Type: text/html`, `Content-Disposition: inline`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store` и `Content-Security-Policy: sandbox allow-scripts; default-src 'none'; script-src` с sha256-хешами встроенных скриптов этой версии, `style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'self'`.

#### Scenario: Посторонний скрипт
- **WHEN** в html версии оказался бы скрипт с другим хешем
- **THEN** браузер не исполняет его по CSP

#### Scenario: Встраивание чужим сайтом
- **WHEN** сторонний сайт встраивает html дашборда во фрейм
- **THEN** браузер запрещает это по `frame-ancestors 'self'`

### Requirement: Маршрутов шаблонов экспорта нет
Маршруты шаблонов экспорта MUST NOT существовать.

#### Scenario: Старый маршрут
- **WHEN** клиент вызывает `GET /api/v1/templates`
- **THEN** ответ 404
