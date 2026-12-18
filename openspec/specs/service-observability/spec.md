# service-observability Specification

## Purpose

Позволяет внешнему мониторингу (docker, systemd, Prometheus) видеть, жив ли бот и как он работает: сколько отчётов прошло и упало, сколько длятся сборы, как часто сбоит доставка.

## Requirements

### Requirement: Отдельный внутренний адрес
Эндпоинты `/metrics`, `/healthz` и `/readyz` SHALL обслуживаться отдельным HTTP-сервером на адресе `metrics.addr` (по умолчанию `127.0.0.1:9090`), если `metrics.enabled` равен `true`. По умолчанию `metrics.enabled` равен `false`, и сервер не запускается. Публичный HTTP API MUST NOT отдавать эти эндпоинты.

#### Scenario: Запрос метрик на публичный порт
- **WHEN** клиент запрашивает `/metrics`, `/healthz` или `/readyz` на порту публичного API
- **THEN** ответ 404

#### Scenario: Сервер отключён
- **WHEN** `metrics.enabled` не задан или равен `false`
- **THEN** бот стартует, внутренний сервер не слушает ни один порт

### Requirement: Healthcheck
`GET /healthz` SHALL отвечать `200` с телом `ok` без обращения к БД и внешним сервисам. `GET /readyz` SHALL отвечать `200` с телом `ok`, если сервис готов по требованиям `system-status`, или `503` с безопасным сообщением.

#### Scenario: База недоступна
- **WHEN** PostgreSQL не отвечает
- **THEN** `/healthz` отвечает 200, а `/readyz` отвечает 503 не позднее чем через ~2 секунды

#### Scenario: Metabase лежит
- **WHEN** Metabase недоступен, а все проверки готовности проходят
- **THEN** `/healthz` и `/readyz` отвечают 200

### Requirement: Метрики запусков отчётов
`/metrics` SHALL отдавать счётчик запусков отчётов по типу и итогу и гистограмму длительности запусков по типу. Метки с именем отчёта, логином, токеном и IP MUST NOT использоваться. Значения SHALL совпадать с записями журнала запусков с момента старта процесса.

#### Scenario: Упавший запуск
- **WHEN** запуск отчёта по cron завершился итогом `failed`
- **THEN** `prism_report_runs_total{kind="cron",status="failed"}` увеличился на 1, метки `report` нет

### Requirement: Метрики сбора и доставки
`/metrics` SHALL отдавать длительность и число ошибок сбора по компоненту источника (`src.postgres`, `src.prometheus` и т.д.), а ошибки — ещё по причине; метки с именем отчёта и узла MUST NOT использоваться. Гистограмма длительности сбора SHALL различать сборы до 600 секунд. `/metrics` SHALL отдавать число повторов, успешных отправок, длительность и итоговых ошибок (с причиной) по операции канала доставки.

#### Scenario: Ошибка запроса pg
- **WHEN** узел `src.postgres` завершился ошибкой
- **THEN** `prism_collector_errors_total{component="src.postgres",reason="other"}` увеличился на 1

#### Scenario: Повтор отправки
- **WHEN** отправка документа в Telegram прошла со второй попытки
- **THEN** `prism_delivery_retries_total{op="telegram.SendDocument"}` и `prism_delivery_sent_total{op="telegram.SendDocument"}` увеличились на 1, `prism_delivery_failures_total` для этой операции не изменился

### Requirement: Состояние планировщика и версия
`/metrics` SHALL отдавать `prism_scheduler_running` (1, если cron-задачи запущены, 0, если остановлены из админки) и `prism_build_info` с версией и коммитом в метках.

#### Scenario: Админ остановил задачи
- **WHEN** админ нажал «остановить задачи» в админке
- **THEN** `prism_scheduler_running` равен 0, а `/healthz` по-прежнему отвечает 200

### Requirement: Причина ошибки в метках
Метка `reason` SHALL принимать только значения `canceled`, `timeout`, `http_4xx`, `http_5xx`, `other`, а для успешного исхода (`status="ok"`) — пустое значение. Текст ошибки MUST NOT попадать в метки.

#### Scenario: Таймаут
- **WHEN** операция завершилась по истечении дедлайна контекста
- **THEN** ошибка учтена с `reason="timeout"`

#### Scenario: Ошибка Telegram API
- **WHEN** Telegram ответил ошибкой с кодом 403
- **THEN** ошибка учтена с `reason="http_4xx"`

### Requirement: Учёт доставки по получателям
`/metrics` SHALL отдавать `prism_delivery_recipient_total{channel,status,reason}`: каждая попытка доставить сообщение получателю учитывается ровно один раз со `status` `ok` или `failed`, включая ошибки до обращения к каналу. `channel` — `tg`, `max`, `smtp`, `smb` или `unknown` для неподдерживаемого типа получателя.

#### Scenario: Пустой получатель
- **WHEN** у Telegram-получателя не задан чат
- **THEN** `prism_delivery_recipient_total{channel="tg",status="failed",reason="other"}` увеличился на 1

#### Scenario: Неизвестный тип получателя
- **WHEN** тип получателя не поддерживается
- **THEN** `prism_delivery_recipient_total{channel="unknown",status="failed",reason="other"}` увеличился на 1

### Requirement: HTTP-повторы к источникам
`/metrics` SHALL отдавать число повторов HTTP-запросов к источникам и число неудачных запросов после повторов с меткой причины. Адрес источника MUST NOT попадать в метки.

#### Scenario: Источник недоступен
- **WHEN** источник отклонял TCP-подключение во всех четырёх попытках
- **THEN** `prism_source_http_retries_total` увеличился на 3, `prism_source_http_failures_total{reason="other"}` — на 1

### Requirement: Метрики публичного HTTP API
`/metrics` SHALL отдавать `prism_http_requests_total{route,code}` и `prism_http_request_duration_seconds{route}`, где `route` — шаблон маршрута, без значений параметров пути. Запросы, не совпавшие ни с одним маршрутом, MAY не учитываться.

#### Scenario: Запрос отчёта по ссылке
- **WHEN** клиент получил ответ 200 по действующей публичной ссылке
- **THEN** `prism_http_requests_total{route="GET /api/v1/public/report/{token}",code="200"}` увеличился на 1

### Requirement: Метрики Telegram-бота
`/metrics` SHALL отдавать `prism_bot_updates_total{type,command,status}` и `prism_bot_update_duration_seconds{type}`. `type` — `message`, `callback` или `other`; `command` — имя известной боту команды или кнопки, иначе `other`; `status` — `ok` или `error` по результату обработки.

#### Scenario: Произвольные данные кнопки
- **WHEN** пришёл callback с данными, не известными боту
- **THEN** учтён с `command="other"`

### Requirement: Метрики пула PostgreSQL
При включённом сервере метрик `/metrics` SHALL отдавать текущее число занятых, простаивающих, всех и максимум соединений пула, а также накопленные число и суммарное время ожидания выдачи соединения и число выдач при пустом пуле.

#### Scenario: Scrape
- **WHEN** Prometheus запрашивает `/metrics`
- **THEN** ответ содержит `prism_db_pool_acquired_conns` с текущим значением пула

### Requirement: Метрики Lua-скриптов
`/metrics` SHALL отдавать длительность выполнения шага Lua-обработки и число его ошибок (с причиной) по имени скрипта; скрипт, заданный текстом в отчёте, учитывается как `script="inline"`.

#### Scenario: Ошибка скрипта
- **WHEN** скрипт `normalize` вернул ошибку
- **THEN** `prism_lua_errors_total{script="normalize",reason="other"}` увеличился на 1

### Requirement: Описание метрик
Каждая метрика `prism_*` SHALL иметь Help-строку на русском, объясняющую смысл. В репозитории SHALL быть `docs/metrics.md` с каждой метрикой `prism_*`: имя, тип, метки, смысл, пример PromQL.

#### Scenario: Новая метрика
- **WHEN** в `/metrics` есть метрика `prism_*`
- **THEN** она описана в `docs/metrics.md`


### Requirement: Секреты источников не попадают в диагностический журнал
Диагностические записи о генерации отчёта и ошибках его запросов MUST NOT содержать значения секретов источников. Название отчёта и запроса SHALL оставаться доступным для поиска ошибки.

#### Scenario: Ошибка вычисления параметра
- **WHEN** вычисление параметра запроса с настроенным секретом завершается ошибкой
- **THEN** журнал содержит идентификатор отчёта и запроса, но не значение секрета

#### Scenario: Отладочный журнал генерации
- **WHEN** генерация отчёта с настроенным секретом выполняется с отладочным уровнем журнала
- **THEN** запись о начале генерации не содержит значение секрета

### Requirement: Метрики узлов графа
`/metrics` SHALL отдавать гистограмму длительности исполнения узлов и счётчик ошибок узлов с метками `component` и кодом ошибки. Метки с именем отчёта или `node_id` MUST NOT использоваться.

#### Scenario: Ошибка SQL-узла
- **WHEN** узел `xf.sql` завершился `sql_failed`
- **THEN** счётчик ошибок узлов с `component="xf.sql"` и `code="sql_failed"` увеличился на 1, без метки отчёта

### Requirement: Метрики очереди, планировщика, LDAP и хранилища
`/metrics` SHALL отдавать длину очереди, число исполняемых и завершённых запусков по состоянию и типу, время генерации, число доставок `failed` и `unknown`, задержку и ошибки применения расписаний, возраст и ошибки синхронизации LDAP, объём артефактов и результат очистки. Метки с именем отчёта, логином, токеном и IP MUST NOT использоваться.

#### Scenario: Очередь
- **WHEN** в очереди 5 заданий
- **THEN** метрика длины очереди равна 5

### Requirement: Метрики API личного кабинета
HTTP-метрики ЛК SHALL использовать шаблон маршрута, а не фактический путь, и дополняться счётчиком входов по источнику (`local`, `ldap`) и результату. Длительность запроса измеряется на сервере без скачивания тела файла.

#### Scenario: Маршрут с ID
- **WHEN** запрошен `GET /api/v1/reports/<uuid>`
- **THEN** метрика записана с маршрутом `/api/v1/reports/{id}`
