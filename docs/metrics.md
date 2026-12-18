# Метрики

Prometheus-сервер поднимается на `metrics.addr` (по умолчанию `127.0.0.1:9090`, env `PRISM_METRICS_ADDR`), только если `metrics.enabled: true` (`PRISM_METRICS_ENABLED`).

- `/metrics` отдаёт метрики.
- `/healthz` возвращает `ok` (200), пока HTTP-сервер отвечает. Запросов к внешним источникам нет.
- `/readyz` возвращает `ok` (200), если PostgreSQL доступен и схема совместима, исполнитель удерживает блокировку, планировщик загрузил расписание, а в `storage.path` можно писать. Для проверки БД отведено до двух секунд. При неготовности сервер возвращает 503. Доступный для записи `storage.path` требуется и при `web.enabled: false`. Отказ LDAP и источников отчётов на готовность не влияет.

Кроме `prism_*` экспортируются стандартные `go_*` и `process_*`.

## Что изменилось

- Из метрик запусков убрана метка `report`. Панели по итогу и длительности можно группировать по `kind`.
- Вместо удалённой `sbot_report_last_success_timestamp_seconds` используйте журнал `GET /api/v1/runs` и правила алертов с событием `recovered` для отдельных отчётов. Для общего числа успехов используйте `prism_report_runs_total{status="succeeded"}`.
- Сбор агрегируется по `component`. Из HTTP-метрик источников убрана метка `host`.

## Запуски отчётов

Метрики очереди читаются одним запросом из PostgreSQL при сборе `/metrics`. Ряды по типу и состоянию публикуются при наличии соответствующих записей. По умолчанию терминальные записи хранятся 365 дней (`runs.retention`, `PRISM_RUNS_RETENTION`) и очищаются ежедневно. При ошибке чтения глубина очереди и общее число исполняемых запусков принимают значение `NaN`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_run_queue_depth` | gauge | — | Число ожидающих запусков (`queued`) |
| `prism_run_queue_running` | gauge | — | Число исполняемых запусков (`running`) |
| `prism_run_queue_running_by_kind` | gauge | `kind` | Число исполняемых запусков каждого типа |
| `prism_run_queue_completed` | gauge | `state` (succeeded/skipped/partial/failed/interrupted/cancelled), `kind` | Число терминальных записей в журнале, включая отменённые, пропущенные и прерванные при рестарте |
| `prism_report_runs_total` | counter | `kind`, `status` | Итоги, переданные регистратору после сохранения результата исполнения, с момента старта процесса |
| `prism_report_run_duration_seconds` | histogram | `kind` | Длительность зарегистрированного запуска (`FinishedAt - StartedAt`) |
| `prism_report_generation_duration_seconds` | histogram | `kind` | Длительность сбора, обработки и экспорта отчёта до публикации и доставки |

## Фоновые очистки

Планировщик запускается на экземпляре, удерживающем блокировку исполнителя. Он очищает live-результаты каждые 10 минут, артефакты каждый час, а версии дашбордов, аудит, журнал запусков, ключи идемпотентности и истёкшие учётные данные ежедневно. Задачи с часовым и суточным интервалами также выполняются при старте владельца блокировки. Ошибка одной задачи не отменяет остальные и учитывается до следующей попытки этой задачи.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_cleanup_last_attempt_timestamp_seconds` | gauge | `cleanup` | Unix-время завершения последней попытки |
| `prism_cleanup_last_attempt_success` | gauge | `cleanup` | 1 при успехе, 0 при ошибке |

Метка `cleanup` содержит только фиксированный вид задачи. До первой попытки ряда для задачи нет.

## Хранилище артефактов

Метрики публикуются при настроенном `storage.path`. Исполнитель учитывает очистку при получении блокировки и затем каждый час. Удаления, подтверждённые транзакцией, учитываются и при частичном сбое прохода.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_artifact_storage_used_bytes` | gauge | — | Байты, зафиксированные в квоте PostgreSQL. Значение читается при каждом сборе с таймаутом 2 с. При ошибке метрика принимает `NaN`. |
| `prism_artifact_cleanup_deleted_total` | counter | — | Число удалённых записей артефактов. Файлы без записи в БД в счётчик не входят. |
| `prism_artifact_cleanup_errors_total` | counter | — | Число проходов с ошибкой. Обычная отмена при остановке в счётчик не входит. |

## Правила алертов

Метка `event` принимает значения `failed`, `partial`, `interrupted` и `recovered`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_alerts_sent_total` | counter | `event` | Уведомления, доставленные по правилам |
| `prism_alerts_suppressed_total` | counter | `event` | Совпадения, для которых ещё действует cooldown |
| `prism_alerts_failed_total` | counter | `event` | Уведомления по правилам с ошибкой доставки, включая таймаут |

## Узлы графа

Метрики обновляются при завершении графа. Метка `component` содержит имя компонента из реестра, а `code` — стабильный код ошибки. Для поиска отдельного исполнения в журнале используются поля логов `run_id` и `node_id`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_node_duration_seconds` | histogram | `component` | Длительность начатых узлов, включая прерванные во время исполнения |
| `prism_node_errors_total` | counter | `component`, `code` | Число узлов со статусом `failed` |

У источников метка `component` начинается с `src.`. Метрики исполнения Lua используют `component="xf.lua"`.

## Сбор данных

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_collector_duration_seconds` | histogram | `component` | Длительность исполнения узла источника, с бакетами до 600 секунд |
| `prism_collector_errors_total` | counter | `component`, `reason` | Ошибки узлов источников по причине сбоя |

## Доставка

Операция `op` — имя вызова в `retry.Do`, например `smtp.Send`, `smb.Upload`, `telegram.DeleteMsg`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_delivery_sent_total` | counter | `op` | Операции, завершившиеся успехом (после всех повторов) |
| `prism_delivery_failures_total` | counter | `op`, `reason` | Операции, завершившиеся ошибкой: исчерпаны повторы или ошибка permanent. Отмена ctx не считается |
| `prism_delivery_retries_total` | counter | `op` | Принятые решения о повторе (инкремент перед паузой) |
| `prism_delivery_duration_seconds` | histogram | `op` | Длительность всей операции с повторами |
| `prism_delivery_recipient_total` | counter | `channel` (tg/max/smtp/smb/unknown), `status` (ok/failed/unknown), `reason` | Итог по каждому получателю в `Dispatcher.Send`. При `ok` причина пуста |

Статус `failed` означает известную ошибку доставки, для которой в журнале используется
код `delivery_failed`. Статус `unknown` означает, что исход хотя бы одной отправки
получателю не удалось подтвердить, в том числе при сбое записи подтверждения.
Соответствующий код журнала — `delivery_unknown`. Метрика учитывает итоги,
полученные диспетчером. Восстановленные после рестарта состояния доступны в журнале запуска.

## HTTP-запросы к источникам

Пишутся в `retry.RoundTripper`. 3 повтора, паузы 15 с, 45 с, 135 с.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_source_http_retries_total` | counter | — | Решения о повторе. Счётчик увеличивается перед паузой, поэтому учитывает повторы, отменённые во время паузы |
| `prism_source_http_failures_total` | counter | `reason` | Запрос не удался после всех попыток или прерван отменой ctx |

## Подключения к источникам

Режим выбирается при старте. В режиме `db` число подключений запрашивается при каждом сборе метрик с таймаутом 2 с.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_connections_total` | gauge | `source` (`db`) | Число подключений в PostgreSQL. При ошибке чтения из БД значение равно `NaN`. |

## HTTP API и входы в ЛК

Метка `route` содержит шаблон маршрута. Для ЛК и маршрутов `/api/v1/auth/` она содержит только шаблон пути, например `/api/v1/reports/{id}`. Для публичного API шаблон включает метод.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_http_requests_total` | counter | `route`, `code` | Запросы по маршруту и коду ответа (по умолчанию 200) |
| `prism_http_request_duration_seconds` | histogram | `route` | Длительность обработки. Потоковые ответы ЛК измеряются до записи заголовков файла или первого фрагмента тела. |
| `prism_login_attempts_total` | counter | `source` (local/ldap), `result` (success/denied/failed) | Результаты проверок учётных данных при входе. Успех фиксируется после сохранения аудита проверки |

## Telegram-бот

Метрики апдейтов пишет middleware в `tg_bot/router.go` после `PanicRecovery`.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_bot_updates_total` | counter | `type` (message/callback/other), `command`, `status` (ok/error) | Обработанные апдейты. `command`: команда из `botCommands` (`start`, `help`, `admin`, `add`) или префикс данных из `botCallbacks`; иначе `other` |
| `prism_bot_update_duration_seconds` | histogram | `type` | Длительность обработки апдейта |
| `prism_admin_notify_undelivered_total` | counter | — | Административные уведомления, для которых не нашлось ни одного подходящего администратора с привязанным Telegram |

## Пул БД

Регистрируются в `module_http.go` вместе с сервером метрик, значения читаются из `pgxpool.Stat()` при скрейпе.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_db_pool_acquired_conns` | gauge | — | Занятые соединения |
| `prism_db_pool_idle_conns` | gauge | — | Простаивающие соединения |
| `prism_db_pool_total_conns` | gauge | — | Всего соединений |
| `prism_db_pool_max_conns` | gauge | — | Максимальный размер пула |
| `prism_db_pool_acquire_total` | counter | — | Успешные получения соединения |
| `prism_db_pool_empty_acquire_total` | counter | — | Получения при пустом пуле (с ожиданием) |
| `prism_db_pool_acquire_wait_seconds_total` | counter | — | Суммарное время получения соединения, секунды |

## Синхронизация LDAP

Метрики обновляются после фоновой проверки LDAP-учёток.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_ldap_sync_last_success_age_seconds` | gauge | — | Секунды с завершения последнего цикла с кандидатами и без ошибок. Значение `NaN` до первого такого цикла. Пустой и отменённый циклы возраст не сбрасывают. |
| `prism_ldap_sync_errors_total` | counter | `category` (`directory`, `database`) | Ошибки AD и БД при проверке учёток. Ошибка чтения списка кандидатов считается как `database`. Отмена контекста не считается. |

## Lua

Метрики узла `xf.lua` используют метку `script` с именем библиотечного скрипта или значением `inline` для встроенного скрипта. Метка `reason` содержит код ошибки узла.

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_lua_duration_seconds` | histogram | `script` | Длительность выполнения узла Lua |
| `prism_lua_errors_total` | counter | `script`, `reason` | Ошибки выполнения узла Lua |

## Планировщик

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_scheduler_running` | gauge | — | 1, пока планировщик запущен, 0 после остановки |
| `prism_scheduler_apply_delay_seconds` | histogram | — | Время от записи желаемой ревизии в БД до её успешного применения, включая первичную сборку после запуска |
| `prism_scheduler_apply_errors_total` | counter | `code` | Ошибки чтения ревизии (`revision_unavailable`), загрузки расписания (`load_failed`), разбора крона (`invalid_cron`) и записи подтверждения (`apply_failed`) |

## Служебные

| Метрика | Тип | Метки | Что значит |
|---|---|---|---|
| `prism_build_info` | gauge | `version`, `commit` | Всегда 1; версия и коммит сборки (`cli/run.go`) |

## Метка `reason`

Функция `metrics.Reason(err)`, порядок проверок:

| Значение | Условие |
|---|---|
| `canceled` | `errors.Is(err, context.Canceled)` |
| `timeout` | `context.DeadlineExceeded` или `net.Error.Timeout()` |
| `http_4xx` / `http_5xx` | `*telegoapi.Error` (по `ErrorCode`) или `*httplib.HTTPError` (по `Code`) |
| `other` | всё остальное |

## Особенности

- Не учитываются: запросы, не совпавшие с маршрутом (404 мультиплексора), и паники в HTTP-обработчиках.
- Неизвестные команды и callback'и бота дают `command="other"`. Апдейты, не подошедшие ни под один обработчик, считаются со `status="ok"`.
- `channel="unknown"` — неподдерживаемый тип получателя.
- У MAX-бота входящих апдейтов нет, метрик бота для него нет.
- Метрики пула есть только при включённом сервере метрик.
- `prism_delivery_failures_total` и `prism_delivery_recipient_total` считают разное: первая — операции `retry.Do`, вторая — получателей.

## Примеры PromQL

Доля доставок с ошибкой или неподтверждённым исходом по каналу за 1 час:

```promql
sum by (channel) (increase(prism_delivery_recipient_total{status=~"failed|unknown"}[1h]))
/
sum by (channel) (increase(prism_delivery_recipient_total[1h]))
```

p95 длительности сбора по типу источника:

```promql
histogram_quantile(0.95,
  sum by (le, component) (rate(prism_collector_duration_seconds_bucket[1h])))
```

Десять типов источников с наибольшим числом ошибок за сутки:

```promql
topk(10, sum by (component) (increase(prism_collector_errors_total[24h])))
```

RPS и p95 HTTP API по маршруту:

```promql
sum by (route) (rate(prism_http_requests_total[5m]))

histogram_quantile(0.95,
  sum by (le, route) (rate(prism_http_request_duration_seconds_bucket[5m])))
```

Среднее ожидание соединения пула БД (секунды на получение):

```promql
rate(prism_db_pool_acquire_wait_seconds_total[5m]) / rate(prism_db_pool_acquire_total[5m])
```
