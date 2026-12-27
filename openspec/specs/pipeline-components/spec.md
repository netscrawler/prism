# pipeline-components Specification

## Purpose

Реестр компонентов — единственный источник правды о типах узлов отчёта: их схемы свойств, правила входов и подключений. Из него строятся валидатор, JSON Schema отчёта и каталог для визуального редактора.

## Requirements

### Requirement: Описание компонента
Каждый компонент SHALL иметь имя `<вид>.<имя>` (`[a-z0-9_.]{3,64}`), вид `source`, `transform`, `check` или `sink`, заголовок, описание, JSON Schema свойств 2020-12, правила входов (`min`, `max`, значим ли порядок), требование `connection` и его вид, число выдаваемых таблиц. Пользовательских компонентов нет.

#### Scenario: Неизвестный компонент
- **WHEN** узел ссылается на `src.oracle`
- **THEN** ошибка с путём `/nodes/<i>/component`

#### Scenario: Неизвестное свойство
- **WHEN** у узла `xf.sql` есть свойство `query`
- **THEN** ошибка с путём к свойству

### Requirement: Компоненты-источники
Источники SHALL быть по одному на тип коллектора: `src.metabase`, `src.appmetrica`, `src.jira`, `src.postgres`, `src.prometheus`, `src.grafana_alerts`, `src.zabbix`, `src.http`; свойства — поля карточки v1 (`query`, `params`, `options`, `secret` у `src.http`). Имя именованного источника задаётся `connection`; `card_uuid` остаётся у `src.metabase` (UUID карточки), `src.http` (полный URL) и `src.appmetrica`, `src.jira`. Источник выдаёт одну таблицу.

#### Scenario: Вид подключения
- **WHEN** у `src.postgres` указано подключение вида `zabbix`
- **THEN** ошибка `connection_kind_mismatch`

#### Scenario: Синглтон без подключения
- **WHEN** у `src.jira` нет `connection`
- **THEN** используется подключение `default`

### Requirement: Преобразования, проверка и выход
`xf.sql` SHALL иметь свойство `sql` и выдавать одну таблицу. `xf.lua` SHALL иметь ровно одно из `script` и `script_name` и необязательное `outputs` (таблицы и колонки с типами). `qa.assert` SHALL иметь `sql` и `on_fail: fail|warn` (по умолчанию `fail`) и не выдавать таблиц. `snk.report` SHALL иметь `title`, `file_name`, `formats` и `layout` по схеме движка экспорта.

#### Scenario: script и script_name вместе
- **WHEN** у `xf.lua` заданы оба свойства
- **THEN** ошибка проверки

### Requirement: Проверка layout выхода
Свойства `snk.report` SHALL проверяться функцией проверки движка экспорта с именами таблиц входов узла: ошибки layout возвращаются с путями внутри узла. Допустимые форматы берутся из реестра движка.

#### Scenario: Блок ссылается не на вход
- **WHEN** блок layout ссылается на таблицу, которой нет среди входов `snk.report`
- **THEN** ошибка `/nodes/<i>/properties/layout/…/table`

### Requirement: Одна схема для всех потребителей
Валидатор DSL, JSON Schema отчёта и каталог компонентов SHALL строиться из одного реестра. На общем наборе валидных и невалидных примеров схема и валидатор MUST давать одинаковый вердикт.

#### Scenario: Общий набор примеров
- **WHEN** каждый пример набора проверяется JSON Schema и валидатором
- **THEN** вердикты совпадают

### Requirement: Проверка опций src.http
Сервер SHALL проверять вложенные свойства `src.http` при проверке и сохранении отчёта, указывая путь к ошибочному полю внутри `properties/options`. Непустой `timeout` MUST быть строкой положительной длительности. Имена в `headers` MUST быть уникальны без учёта регистра.

#### Scenario: Неверный тайм-аут в JSON
- **WHEN** у первого узла в `timeout` указано `"30"`, `"0s"` или отрицательная длительность
- **THEN** проверка отклоняет документ с указанием `/nodes/0/properties/options/timeout` относительно DSL

#### Scenario: Повтор заголовка в JSON
- **WHEN** автор передаёт заголовки `X-Review` и `x-review` в одном узле в обход формы
- **THEN** сервер запрещает сохранение и указывает конфликтующий ключ в `options/headers` без значения заголовка
