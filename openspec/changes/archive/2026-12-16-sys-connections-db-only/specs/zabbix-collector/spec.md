# Spec Delta

## ADDED Requirements

### Requirement: Хранение подключений Zabbix
Источники Zabbix SHALL описываться подключениями вида `zabbix` в PostgreSQL с полями `url`, `token` и `timeout` (по умолчанию 30s). Запись без URL или токена MUST отклоняться. Токен передаётся как Bearer и MUST маскироваться в логах и ошибках.

#### Scenario: Нет токена
- **WHEN** сохраняется подключение Zabbix без токена
- **THEN** сохранение отклоняется

## REMOVED Requirements

### Requirement: Конфигурация источников
**Reason**: Настройки источников и их валидация перенесены в PostgreSQL.
