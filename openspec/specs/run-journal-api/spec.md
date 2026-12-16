# run-journal-api Specification

## Purpose

Журнал запусков в личном кабинете и выбор периода запуска: полный журнал для editor и admin, свои запуски для viewer.

## Requirements

### Requirement: Полный журнал
Editor и admin SHALL видеть все запуски, кроме чужих `preview`, с фильтрами `report_id`, `actor_id`, `type`, `state`, `from`, `to` и пагинацией. Запись содержит версии, этапы и телеметрию узлов. Журнал возвращает сохранённые `from`, `to`, `timezone`, `preset` или `period: null`. Поле `artifacts` содержит пустой массив до подключения хранилища в L7.4. Поадресные статусы доставки входят в L7.5. Данные отчёта в журнал не записываются.

#### Scenario: Чужой preview
- **WHEN** editor запрашивает журнал, где есть preview другого editor
- **THEN** этого запуска в списке нет, прямое чтение — 404

### Requirement: Свои запуски viewer
Viewer SHALL видеть только свои запуски по отчётам, доступным ему сейчас, в виде `{id, report_id, report_title, mode, state, created_at, started_at, finished_at, period, artifacts, error, skip_reason}`. Чужой запуск — 404. После понижения до viewer запуски `test` и `manual` исключаются из списка и прямого чтения (404).

#### Scenario: Доступ к отчёту отозван
- **WHEN** viewer потерял доступ к отчёту
- **THEN** его прежние запуски этого отчёта не видны

### Requirement: Безопасные ошибки журнала
Ошибка запуска в ответах SHALL содержать только безопасные `code`, `message` и `request_id`. SQL, тела ответов источников, пути файлов, адреса получателей, тексты кода и стек MUST NOT выдаваться.

#### Scenario: Ошибка SQL-узла
- **WHEN** запуск упал на SQL
- **THEN** ответ содержит код `sql_failed` без текста SQL
