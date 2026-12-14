# Design

## Context

- Очередь `runs` и `Enqueue` — L7.1; снимок исполнитель использует как `pipeline.Snapshot` (S2.3); параметры — S3.1; ревизии подключений — S1.1; граф зависимостей — L5.1.
- Предпосылка: архивирован L7.1. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Порядок обработки запроса
Синтаксис и лимиты → аутентификация → видимость отчёта (404) → право режима → поиск `Idempotency-Key` (найден: тот же fingerprint — 202 с прежним ID, иначе 409) → проверка `report_revision` → проверка тела (`export_nodes`, период, `params.Validate`) → транзакция: снимок, `Enqueue`, запись ключа, аудит → 202.

### D2. Идемпотентность
`idempotency_keys(account_id, key, fingerprint, run_id, created_at)`, PK `(account_id, key)`; fingerprint — SHA-256 канонического JSON `{report_id, mode, report_revision, period, params, export_nodes (отсортированы), destination, confirm}`. Конкуренция: `INSERT ... ON CONFLICT DO NOTHING RETURNING` в той же транзакции; при конфликте — откат и чтение существующей записи. Истечение — проверка `created_at > now()-24h` при поиске; очистка — ежедневно.

### D3. Один незавершённый запуск
Частичный уникальный индекс `runs(author_id, report_id) where state in ('queued','running') and kind in ('web','test','manual','lk')` → `run_in_progress`. `production_run_in_progress` — индекс L7.1 по боевым.

### D4. Снимок и `dependency_changed`
`snapshot jsonb` в `runs`: DSL, тексты Lua, получатели и чаты (без секретов), `connection_revisions map[name]int`, `secret_revisions`, период, параметры с источником. При переходе в `running` воркер в транзакции сверяет ревизии подключений и секретов с текущими; несовпадение — `failed/dependency_changed`; иначе расшифровывает нужные значения в память запуска.

Решение пользователя (2026-12-14): с L7.2 проверка удаления секретов учитывает также ссылки из снимков незавершённых запусков. Защита по сохранённым DSL входит в S2.2.

### D5. Перепроверки
`runs.Authorize(ctx, run, stage)` перед стартом и перед каждой доставкой: читает учётку, роль, доступ (предикат L4.1), архивность, LDAP-состояние, привязку; для cron — связь `report_crons`, `enabled`, `event_type`. Результат — продолжить или отменить с причиной; доставки после отказа не начинаются.

### D6. Dedup
`dedup_state(report_id pk, hash, updated_at)`; сравнение и обновление под `SELECT ... FOR UPDATE` строки отчёта в транзакции боевого запуска; обновление — только при итоге `succeeded`.

## Risks / Trade-offs

- [Снимок раздувает `runs`] → DSL до 100 KiB (LK-OPS-06), снимки очищаются с журналом (365 дней).
