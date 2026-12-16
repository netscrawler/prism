# Design

## Context

- `dashboard_versions` с `script_hashes`, `defaults` — E5.1; предикат видимости отчёта — L4.1; публичный обработчик — L7.7.
- Предпосылка: архивирован E5.1. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Отдача html
Помощник `httplib.WriteDashboard(w, html io.Reader, hashes []string)` выставляет заголовки EXP-DSH-08 и стримит файл. Используется маршрутом версии, живым режимом (E6.1) и публичной ссылкой. Отдача файла с диска, без загрузки в память целиком.

### D2. Видимость версий
Доступ к версиям проверяется только предикатом доступа к отчёту (L4.1), а не авторством запуска: это явное исключение из правил журнала (EXP-DSH-06).

### D3. Публичная ветка
В публичном обработчике после проверок ссылки, отчёта и создателя: если у отчёта есть узел с `html` — `SELECT … FROM dashboard_versions WHERE report_id=$1 AND node_id=$first_html_node AND defaults ORDER BY created_at DESC LIMIT 1`; иначе — генерация (L7.7).
