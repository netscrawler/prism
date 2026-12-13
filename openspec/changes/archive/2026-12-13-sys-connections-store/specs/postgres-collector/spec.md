# Spec Delta

## MODIFIED Requirements

### Requirement: Конфигурация баз
Базы SHALL описываться подключениями вида `postgres` (имя → `dsn`, `read_only`, `statement_timeout`, `max_conns`): из БД, а до импорта подключений — из секции конфига `databases`. `read_only` по умолчанию `true` и включает `default_transaction_read_only=on` для всех соединений базы. DSN MUST маскироваться при выводе конфига в лог и MUST NOT возвращаться из БД наружу.

#### Scenario: read_only на соединении
- **WHEN** база описана с `read_only: true` (или без поля)
- **THEN** `show default_transaction_read_only` в соединении коллектора возвращает `on`

#### Scenario: Маскирование DSN
- **WHEN** конфиг выводится в лог
- **THEN** DSN баз из `databases` не отображаются в открытом виде

#### Scenario: База недоступна при старте
- **WHEN** база из конфига недоступна в момент запуска бота
- **THEN** бот стартует, пишет предупреждение, а ошибка возвращается при сборе запроса к этой базе

#### Scenario: Подключение из БД
- **WHEN** подключения импортированы в БД
- **THEN** коллектор берёт DSN из подключения `postgres`, а секция `databases` конфига игнорируется
