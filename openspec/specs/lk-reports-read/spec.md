# lk-reports-read Specification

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
Viewer SHALL получать по отчёту ID, имя, заголовок, `revision`, `uses_period`, `default_period`, разрешённые preset периода, объявления параметров без внутренних деталей и список выходов `{node_id, title, formats, dashboard}`, где `dashboard` — есть ли `html`. DSL, layout, доступ и внутренние пути MUST NOT возвращаться.

#### Scenario: Проекция
- **WHEN** viewer читает доступный отчёт
- **THEN** ответ содержит параметры и выходы, но не содержит `dsl` и `layout`
