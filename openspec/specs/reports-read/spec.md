# reports-read Specification

## Purpose
Чтение отчётов в личном кабинете: editor и admin видят все отчёты с описанием, viewer — только доступные ему отчёты в безопасной проекции, без раскрытия скрытых отчётов.

## Requirements

### Requirement: Видимость отчёта
Admin и editor SHALL видеть все отчёты. Viewer SHALL видеть только активные неархивные отчёты с `all=true` или назначенные хотя бы одной его группе. Недоступный viewer'у отчёт MUST отвечать 404 на чтение и любое действие.

#### Scenario: Отчёт чужой группы
- **WHEN** viewer запрашивает отчёт, назначенный только группе, в которую он не входит
- **THEN** ответ 404

#### Scenario: Выключенный отчёт «для всех»
- **WHEN** viewer запрашивает отчёт с `all=true` и `active=false`
- **THEN** ответ 404

### Requirement: Отчёт для editor и admin
Ответ отчёта для editor и admin SHALL иметь вид `{id, dsl, version, revision, updated_at, updated_by, archived, access:{all, groups}}` и заголовок `ETag`. Общие сущности в `dsl` указываются по имени: `recipients` и `crons` — массивы имён, библиотечный скрипт — `script_name`, подключение — `connection`.

#### Scenario: Чтение отчёта
- **WHEN** editor читает отчёт
- **THEN** ответ содержит DSL v2 со ссылками по имени, `version`, `revision` и `ETag`

### Requirement: Список отчётов
Список SHALL поддерживать фильтры `q` (имя или заголовок), `active`, `archived` (по умолчанию `false`) и `group_id` и пагинацию. Для editor и admin элемент содержит имя, заголовок, активность, `all`, группы, архивность, время изменения и статус последнего запуска; для viewer — только ID, имя, заголовок и `uses_period`. `total` MUST считаться после применения видимости.

#### Scenario: Total для viewer
- **WHEN** в системе 10 отчётов, а viewer видит 3
- **THEN** `total` равен 3

#### Scenario: Архивные по умолчанию
- **WHEN** editor запрашивает список без `archived`
- **THEN** архивные отчёты не входят

#### Scenario: Фильтрация по чужой группе
- **WHEN** viewer передаёт `group_id` группы, в которую не входит
- **THEN** список пуст и `total` равен 0, даже если группе назначен видимый отчёт

### Requirement: Безопасная проекция для viewer
Viewer SHALL получать по отчёту ID, имя, заголовок, `revision`, `uses_period`, `default_period`, разрешённые preset периода, объявления параметров без внутренних деталей и список выходов `{node_id, title, formats, dashboard}` в порядке узлов `snk.report` в `nodes`, где `dashboard` — есть ли `html`. DSL, layout, доступ, внутренние пути, `x-ui`, `options_from`, SQL, названия внутренних таблиц и `pattern` MUST NOT возвращаться.

#### Scenario: Проекция
- **WHEN** viewer читает доступный отчёт
- **THEN** ответ содержит параметры и выходы, но не содержит `dsl` и `layout`

#### Scenario: Несколько выходов
- **WHEN** в `nodes` есть выход PDF с ID `z`, промежуточный узел и выход HTML с ID `a`
- **THEN** `outputs` содержит только `z` и `a` в этом порядке с `dashboard=false` и `dashboard=true` соответственно

#### Scenario: Внутренние данные источника
- **WHEN** в отчёте заданы SQL, имя таблицы, `options_from`, `pattern`, настройки доступа и `x-ui`
- **THEN** в ответе viewer отсутствуют эти настройки и реквизиты источника, регулярное выражение проверяет сервер

### Requirement: Признаки живого режима и динамических вариантов
В `GET /api/v1/reports/{id}` ответ `ReportViewer` SHALL содержать булев `live_enabled` и только при значении `true` — целый `cache_ttl_minutes` от 1 до 1440 с учётом умолчания 10. У каждого параметра MUST быть булев `has_options`, истинный ровно при наличии `options_from` независимо от live. Чтение MUST NOT запускать вычисление вариантов или живого отчёта.

#### Scenario: Живой режим включён
- **WHEN** viewer открывает отчёт с `live.enabled=true`
- **THEN** `live_enabled=true`, а `cache_ttl_minutes` равен явно заданному TTL или 10 при пропущенном TTL

#### Scenario: Живой режим выключен
- **WHEN** `live` отсутствует или `enabled` выключен, даже если в DSL указан TTL
- **THEN** у viewer `live_enabled=false`, ключ `cache_ttl_minutes` отсутствует

#### Scenario: Динамические, статические и свободные значения
- **WHEN** viewer запрашивает детали отчёта с параметрами с `options_from`, со статическим `enum` и без вариантов
- **THEN** значения `has_options` равны соответственно `true`, `false` и `false`, сохраняется `enum`, запусков `view` нет

#### Scenario: Полная проекция
- **WHEN** editor или admin читает ту же ревизию
- **THEN** он получает прежний `ReportFull` с `ETag` и исходным DSL, из которого с учётом серверных умолчаний получаются те же признаки и порядок выходов без дублирования полей viewer

#### Scenario: Нет доступа по ID
- **WHEN** viewer читает неизвестный или скрытый отчёт по ID
- **THEN** сервер одинаково отвечает 404 без признаков, заголовка отчёта и ETag
