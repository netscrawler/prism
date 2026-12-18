## MODIFIED Requirements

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
