# Spec Delta

## MODIFIED Requirements

### Requirement: Таймаут запроса
Каждый запрос `pg` SHALL прерываться по истечении `statement_timeout` подключения.

#### Scenario: Долгий запрос
- **WHEN** `statement_timeout: 1s` и `query = "select pg_sleep(5)"`
- **THEN** запрос завершается ошибкой таймаута примерно через одну секунду

## ADDED Requirements

### Requirement: Хранение подключений PostgreSQL
Базы SHALL описываться в PostgreSQL подключениями вида `postgres` с полями `dsn`, `read_only`, `statement_timeout`, `max_conns`. По умолчанию `read_only` равно `true` и включает `default_transaction_read_only=on` на соединениях коллектора. DSN MUST оставаться зашифрованным в хранилище и маскироваться в логах и ошибках.

#### Scenario: Подключение только для чтения
- **WHEN** у подключения `read_only: true` или поле отсутствует
- **THEN** `show default_transaction_read_only` на соединении коллектора возвращает `on`

#### Scenario: Источник недоступен
- **WHEN** внешняя база из подключения недоступна при старте приложения
- **THEN** приложение стартует, а запрос к этой базе завершается ошибкой

## REMOVED Requirements

### Requirement: Конфигурация баз
**Reason**: Провайдер читает только подключения из PostgreSQL.
