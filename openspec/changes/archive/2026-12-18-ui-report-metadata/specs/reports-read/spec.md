# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
