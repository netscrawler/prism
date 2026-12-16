# Design

## Context

- `internal/pkg/retry` повторяет по паузам; доставщики (`internal/delivery/telegram`, `max`, `smtp`, `smb`) уже различают безнадёжные ошибки. Оркестратор доставляет после генерации. Блокировка исполнителя — L7.1; артефакты — L7.4.
- Предпосылки: архивированы L7.1–L7.4. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Таблица намерений
`delivery_intents(id, run_id, recipient_id, target jsonb (канал, адрес без секретов), artifact_ids uuid[], state, external_ids jsonb, error_code, created_at, updated_at)`. Создание — короткая транзакция; затем сетевой вызов без транзакции; затем короткая транзакция результата.

### D2. Классификация ошибок
`delivery.Outcome{Sent | NotSent | Unknown}`: доставщики возвращают `NotSent` только при доказуемо неотправленном (ошибка dial/TLS до записи тела, HTTP 429/5xx от Telegram/Max до приёма, SMTP 4xx/5xx до `DATA`), всё остальное после начала передачи — `Unknown`. `retry` повторяет только `NotSent`.

### D3. Потеря БД и блокировки
Воркер следит за выделенным соединением с advisory lock (L7.1): обрыв → отмена контекстов всех запусков; новые намерения не создаются (нужна БД). При старте: намерения `pending` у запусков, которые были `running`, → `unknown`; запуск → `interrupted`.

### D4. Итог
Функция `outcome(mode, artifacts, intents, dashboardSaved)` по таблице LK-JOB-18; приоритет LK-JOB-01 (`unknown` → `interrupted` поверх остального). Табличные тесты на каждую строку.
