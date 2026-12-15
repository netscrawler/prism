# Spec Delta

## ADDED Requirements

### Requirement: Хранение подключений Prometheus
Коллектор SHALL читать настройки из подключений `prometheus` и `grafana` в PostgreSQL. Подключение MUST задавать прямой `url` с необязательным `bearer_token` или `basic_auth` либо пару `grafana` и `datasource_uid` со ссылкой на существующее подключение `grafana`. Некорректная комбинация MUST отклоняться при сохранении. Токены и пароли MUST маскироваться в логах и ошибках.

#### Scenario: Ссылка на Grafana
- **WHEN** подключение Prometheus ссылается на отсутствующее подключение Grafana
- **THEN** сохранение отклоняется

#### Scenario: Два способа
- **WHEN** подключение содержит прямой URL и ссылку на Grafana
- **THEN** сохранение отклоняется

## REMOVED Requirements

### Requirement: Конфигурация источников
**Reason**: Настройки источников и их валидация перенесены в PostgreSQL.
