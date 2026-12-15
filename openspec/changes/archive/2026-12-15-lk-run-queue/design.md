# Design

## Context

- `generator.Generator` — канал заданий и пул воркеров в памяти; `orchestrator` вызывает генерацию и доставку; `runlog` пишет `report_runs`; планировщик (L5.3) ставит тики через интерфейс постановки; интерфейсы отмены ожидающих запусков объявлены в L2.1 и L6.3.
- Предпосылки: архивированы ЛК-1…ЛК-6 и SYS-1…SYS-4. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Таблица `runs`
`runs(id uuid, kind, state, report_id, report_name, report_revision, author_id null, author_login null, cron_id null, event_type null, scheduled_at null, created_at, started_at, finished_at, deadline_at, error_code, error_message, skip_reason, snapshot jsonb, ...)`; индексы `(state, created_at, id)` и частичный уникальный `(report_id) where state in ('queued','running') and kind in ('cron','manual')` — подавление второго боевого запуска на уровне БД. Снимок заполняет L7.2. Старый `report_runs` и его запросы удаляются; журнал бота читает `runs`.

По решению пользователя новый журнал начинается пустым. Миграция удаляет старые записи `report_runs` и связанную телеметрию, сохраняя сообщения и состояние алертов. В процессе реализации старую таблицу и её запросы убираем в 3.1 одновременно с переводом текущих читателей и писателей журнала. Этот переход входит в ту же новую миграцию этапа.

### D2. Выбор задания
Воркер: `SELECT ... FROM runs WHERE state='queued' AND (kind <> 'view' OR $view_slots_free) ORDER BY created_at, id FOR UPDATE SKIP LOCKED LIMIT 1` → `running`, `started_at`, `deadline_at`. Число воркеров = `jobs.concurrency`. Квота `view` (половина слотов) считается по `running` view в той же транзакции. Уведомление о новом задании — `NOTIFY runs`, плюс опрос раз в секунду.

### D3. Таймауты
Исполнение под `context.WithDeadline(deadline_at)`; фоновая задача раз в 10 секунд переводит `queued` старше 10 минут в `failed/queue_timeout`. Реальное прекращение DuckDB и Lua — L7.6.

### D4. Единственный исполнитель и рестарт
`pg_try_advisory_lock(<константа>)` на выделенном соединении при старте; неудача — воркер и планировщик не запускаются, readiness false. Потеря соединения с блокировкой — немедленная остановка воркера и прерывание текущих запусков (LK-JOB-17, детали — L7.5). При старте после взятия блокировки: все `running` → `interrupted/process_restarted`.

### D5. Постановка
`runqueue.Enqueue(ctx, q, Run) (id, error)` в транзакции вызывающего: проверка лимита ожидающих (`count(*) where state='queued'`) под advisory xact lock, вставка, для боевых — конфликт уникального индекса = `busy`. Cron: при `busy`/`queue_full` пишет `skipped`-запись сразу.

## Risks / Trade-offs

- [Подсчёт очереди под блокировкой сериализует постановку] → постановок единицы в секунду.
