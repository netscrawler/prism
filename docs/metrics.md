# Метрики

Prometheus-сервер поднимается на `metrics.addr` (по умолчанию `127.0.0.1:9090`, env `METRICS_ADDR`), только если `metrics.enabled: true` (`METRICS_ENABLED`). Эндпоинты:

- `/metrics` — метрики;
- `/healthz` — `ok` (200), когда экземпляр удерживает блокировку исполнителя, планировщик загрузил расписание и БД ответила на пинг за 2 с. В остальных случаях возвращает 503.

Кроме `sbot_*` экспортируются стандартные `go_*` и `process_*`.

## Запуски отчётов

Метрики очереди читаются одним запросом из PostgreSQL при сборе `/metrics`. Ряды завершённых запусков публикуются, пока в журнале есть записи соответствующего типа и состояния. По умолчанию терминальные записи хранятся 365 дней (`runs.retention`, `RUNS_RETENTION`) и очищаются ежедневно. При ошибке чтения глубина очереди и число исполняемых запусков принимают значение `NaN`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_run_queue_depth` | gauge | — | Число ожидающих запусков (`queued`) |
| `sbot_run_queue_running` | gauge | — | Число исполняемых запусков (`running`) |
| `sbot_run_queue_completed` | gauge | `state` (succeeded/skipped/partial/failed/interrupted/cancelled), `kind` | Число терминальных записей в журнале, включая отменённые, пропущенные и прерванные при рестарте |
| `sbot_report_runs_total` | counter | `kind`, `status`, `report` | Итоги, переданные регистратору после исполнения запуска |
| `sbot_report_run_duration_seconds` | histogram | `kind`, `report` | Длительность запуска (`FinishedAt - StartedAt`) |
| `sbot_report_last_success_timestamp_seconds` | gauge | `report` | Unix-время последнего запуска `cron`/`manual` со статусом `succeeded` |

## Хранилище артефактов

Метрики публикуются при настроенном `storage.path`. Исполнитель учитывает очистку при получении блокировки и затем каждый час. Удаления, подтверждённые транзакцией, учитываются и при частичном сбое прохода.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_artifact_storage_used_bytes` | gauge | — | Байты, зафиксированные в квоте PostgreSQL. Значение читается при каждом сборе с таймаутом 2 с. При ошибке метрика принимает `NaN`. |
| `sbot_artifact_cleanup_deleted_total` | counter | — | Число удалённых записей артефактов. Файлы без записи в БД в счётчик не входят. |
| `sbot_artifact_cleanup_errors_total` | counter | — | Число проходов с ошибкой. Обычная отмена при остановке в счётчик не входит. |

## Правила алертов

Метка `event` принимает значения `failed`, `partial`, `interrupted` и `recovered`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_alerts_sent_total` | counter | `event` | Уведомления, доставленные по правилам |
| `sbot_alerts_suppressed_total` | counter | `event` | Совпадения, для которых ещё действует cooldown |
| `sbot_alerts_failed_total` | counter | `event` | Уведомления по правилам с ошибкой доставки, включая таймаут |

## Узлы графа

Метрики обновляются при завершении графа. Метка `component` содержит имя компонента из реестра, а `code` — стабильный код ошибки. Для поиска отдельного исполнения в журнале используются поля логов `run_id` и `node_id`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_node_duration_seconds` | histogram | `component` | Длительность начатых узлов, включая прерванные во время исполнения |
| `sbot_node_errors_total` | counter | `component`, `code` | Число узлов со статусом `failed` |

У источников метка `component` начинается с `src.`. Метрики исполнения Lua используют `component="xf.lua"`.

## Доставка

Операция `op` — имя вызова в `retry.Do`, например `smtp.Send`, `smb.Upload`, `telegram.DeleteMsg`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_delivery_sent_total` | counter | `op` | Операции, завершившиеся успехом (после всех повторов) |
| `sbot_delivery_failures_total` | counter | `op`, `reason` | Операции, завершившиеся ошибкой: исчерпаны повторы или ошибка permanent. Отмена ctx не считается |
| `sbot_delivery_retries_total` | counter | `op` | Принятые решения о повторе (инкремент перед паузой) |
| `sbot_delivery_duration_seconds` | histogram | `op` | Длительность всей операции с повторами |
| `sbot_delivery_recipient_total` | counter | `channel` (tg/max/smtp/smb/unknown), `status` (ok/failed/unknown), `reason` | Итог по каждому получателю в `Dispatcher.Send`. При `ok` причина пуста |

Статус `failed` означает известную ошибку доставки, для которой в журнале используется
код `delivery_failed`. Статус `unknown` означает, что исход хотя бы одной отправки
получателю не удалось подтвердить, в том числе при сбое записи подтверждения.
Соответствующий код журнала — `delivery_unknown`. Метрика учитывает итоги,
полученные диспетчером. Восстановленные после рестарта состояния доступны в журнале запуска.

## HTTP-запросы к источникам

Пишутся в `retry.RoundTripper`. 3 повтора, паузы 15 с, 45 с, 135 с.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_source_http_retries_total` | counter | `host` | Принятые решения о повторе; инкремент перед паузой, поэтому отмена ctx во время паузы повтор всё равно учитывает |
| `sbot_source_http_failures_total` | counter | `host`, `reason` | Запрос не удался после всех попыток или прерван отменой ctx |

## Подключения к источникам

Режим выбирается при старте. В режиме `db` число подключений запрашивается при каждом сборе метрик с таймаутом 2 с.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_connections_total` | gauge | `source` (`db`) | Число подключений в PostgreSQL. При ошибке чтения из БД значение равно `NaN`. |

## Публичный API

Middleware `Metrics` в `api/http/middlewares`. `route` — шаблон маршрута (`r.Pattern`), не URL.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_http_requests_total` | counter | `route`, `code` | Запросы по маршруту и коду ответа (по умолчанию 200) |
| `sbot_http_request_duration_seconds` | histogram | `route` | Длительность обработки (бакеты по умолчанию) |

## Telegram-бот

Метрики апдейтов пишет middleware в `tg_bot/router.go` после `PanicRecovery`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_bot_updates_total` | counter | `type` (message/callback/other), `command`, `status` (ok/error) | Обработанные апдейты. `command`: команда из `botCommands` (`start`, `help`, `admin`, `add`) или префикс данных из `botCallbacks`; иначе `other` |
| `sbot_bot_update_duration_seconds` | histogram | `type` | Длительность обработки апдейта |
| `sbot_admin_notify_undelivered_total` | counter | — | Административные уведомления, для которых не нашлось ни одного подходящего администратора с привязанным Telegram |

## Пул БД

Регистрируются в `module_http.go` вместе с сервером метрик, значения читаются из `pgxpool.Stat()` при скрейпе.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_db_pool_acquired_conns` | gauge | — | Занятые соединения |
| `sbot_db_pool_idle_conns` | gauge | — | Простаивающие соединения |
| `sbot_db_pool_total_conns` | gauge | — | Всего соединений |
| `sbot_db_pool_max_conns` | gauge | — | Максимальный размер пула |
| `sbot_db_pool_acquire_total` | counter | — | Успешные получения соединения |
| `sbot_db_pool_empty_acquire_total` | counter | — | Получения при пустом пуле (с ожиданием) |
| `sbot_db_pool_acquire_wait_seconds_total` | counter | — | Суммарное время получения соединения, секунды |

## Синхронизация LDAP

Метрики обновляются после фоновой проверки LDAP-учёток.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_ldap_sync_last_success_age_seconds` | gauge | — | Секунды с завершения последнего цикла с кандидатами и без ошибок. Значение `NaN` до первого такого цикла. Пустой и отменённый циклы возраст не сбрасывают. |
| `sbot_ldap_sync_errors_total` | counter | `category` (`directory`, `database`) | Ошибки AD и БД при проверке учёток. Ошибка чтения списка кандидатов считается как `database`. Отмена контекста не считается. |

## Lua

Метрики узла `xf.lua` используют метку `script` с именем библиотечного скрипта или значением `inline` для встроенного скрипта. Метка `reason` содержит код ошибки узла.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_lua_duration_seconds` | histogram | `script` | Длительность выполнения узла Lua |
| `sbot_lua_errors_total` | counter | `script`, `reason` | Ошибки выполнения узла Lua |

## Планировщик

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_scheduler_running` | gauge | — | 1, пока планировщик запущен, 0 после остановки |
| `sbot_scheduler_apply_delay_seconds` | histogram | — | Время от записи желаемой ревизии в БД до её успешного применения, включая первичную сборку после запуска |
| `sbot_scheduler_apply_errors_total` | counter | `code` | Ошибки чтения ревизии (`revision_unavailable`), загрузки расписания (`load_failed`), разбора крона (`invalid_cron`) и записи подтверждения (`apply_failed`) |

## Служебные

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `sbot_build_info` | gauge | `version`, `commit` | Всегда 1; версия и коммит сборки (`cli/run.go`) |

## Метка `reason`

Функция `metrics.Reason(err)`, порядок проверок:

| Значение | Условие |
|---|---|
| `canceled` | `errors.Is(err, context.Canceled)` |
| `timeout` | `context.DeadlineExceeded` или `net.Error.Timeout()` |
| `http_4xx` / `http_5xx` | `*telegoapi.Error` (по `ErrorCode`) или `*httplib.HTTPError` (по `Code`) |
| `other` | всё остальное |

## Особенности

- Серии с `report` живут до рестарта процесса: удаление или переименование отчёта их не убирает.
- Не учитываются: запросы, не совпавшие с маршрутом (404 мультиплексора), и паники в HTTP-обработчиках.
- Неизвестные команды и callback'и бота дают `command="other"`. Апдейты, не подошедшие ни под один обработчик, считаются со `status="ok"`.
- `channel="unknown"` — неподдерживаемый тип получателя.
- У MAX-бота входящих апдейтов нет, метрик бота для него нет.
- Метрики пула есть только при включённом сервере метрик.
- `sbot_delivery_failures_total` и `sbot_delivery_recipient_total` считают разное: первая — операции `retry.Do`, вторая — получателей.

## Примеры PromQL

Доля доставок с ошибкой или неподтверждённым исходом по каналу за 1 час:

```promql
sum by (channel) (increase(sbot_delivery_recipient_total{status=~"failed|unknown"}[1h]))
/
sum by (channel) (increase(sbot_delivery_recipient_total[1h]))
```

Отчёты без успеха больше 26 часов:

```promql
time() - sbot_report_last_success_timestamp_seconds > 26*3600
```

p95 длительности сбора по типу источника:

```promql
histogram_quantile(0.95,
  sum by (le, component) (rate(sbot_node_duration_seconds_bucket{component=~"src[.].+"}[1h])))
```

Десять типов источников с наибольшим числом ошибок за сутки:

```promql
topk(10, sum by (component) (increase(sbot_node_errors_total{component=~"src[.].+"}[24h])))
```

RPS и p95 публичного API по маршруту:

```promql
sum by (route) (rate(sbot_http_requests_total[5m]))

histogram_quantile(0.95,
  sum by (le, route) (rate(sbot_http_request_duration_seconds_bucket[5m])))
```

Среднее ожидание соединения пула БД (секунды на получение):

```promql
rate(sbot_db_pool_acquire_wait_seconds_total[5m]) / rate(sbot_db_pool_acquire_total[5m])
```
