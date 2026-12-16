# Proposal

## Why

Версии дашборда уже сохраняются, но их нельзя открыть: ЛК нужен список версий и html, отдаваемый так, чтобы скрипты дашборда не могли ничего сделать за пределами своей страницы. Публичная ссылка на отчёт с дашбордом должна отдавать готовую версию, не нагружая источники. Этап EXP-5, изменение E5.2.

## What Changes

- `GET /lk/reports/{id}/dashboards/{node_id}/versions` — список версий `{run_id, created_at, period, params}`; `GET …/versions/{run_id}` — html версии. Доступны каждому, у кого есть доступ к отчёту, включая viewer, в том числе версии чужих и системных запусков, но без их журнала; без доступа — 404 (EXP-DSH-06, LK-JOB-03).
- Html дашборда и версий отдаётся с `Content-Type: text/html`, `Content-Disposition: inline`, `Content-Security-Policy: sandbox allow-scripts; default-src 'none'; script-src 'sha256-…'; style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'self'` (хеши — из версии), `X-Content-Type-Options: nosniff`, `Cache-Control: no-store`. ЛК показывает его в `iframe sandbox="allow-scripts"` без `allow-same-origin` (EXP-DSH-01, EXP-DSH-08).
- Переключатель версий — на странице ЛК, не внутри html: «Сейчас» и прошлые версии; сравнения версий нет (EXP-DSH-06).
- Публичная ссылка на отчёт с дашбордом отдаёт без нового запуска последнюю версию первого (по порядку `nodes`) узла `snk.report` с `html`, построенную на значениях по умолчанию (параметры из `default`, период — `default_period`); живой запрос по публичной ссылке не делается никогда; подходящей версии нет — 404 `no_version`; заголовки EXP-DSH-08 действуют и здесь; проверки ссылки, `active` и создателя действуют (решение агента, сверка ТЗ), лимиты генерации — нет (EXP-DSH-07, LK-PUB-04).
- Маршрутов шаблонов экспорта нет (404).

Требования: EXP-DSH-06..08. Приёмка: E12, A38; E11 (перенос из E5.1: viewer видит версии системных запусков, но не журнал; без доступа — 404); E02 (перенос из E1.6: CSP-заголовки по EXP-DSH-08).

## Capabilities

### New Capabilities
- `dashboard-access`: просмотр версий дашборда в ЛК и безопасная отдача html дашборда.

### Modified Capabilities
- `public-report-links`: публичная ссылка на отчёт с дашбордом отдаёт последнюю версию на значениях по умолчанию без запуска.

## Impact

- Код: обработчики версий и html, CSP из `script_hashes` версии, ветка дашборда в публичном обработчике (L7.7), OpenAPI.
- Предпосылка: E5.1 в архиве.
