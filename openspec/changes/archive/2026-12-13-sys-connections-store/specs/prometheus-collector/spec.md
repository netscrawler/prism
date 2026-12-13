# Spec Delta

## MODIFIED Requirements

### Requirement: Конфигурация источников
Prometheus и Grafana SHALL использовать подключения видов `prometheus` и `grafana` из БД либо одноимённые секции конфига до импорта. Источник MUST выбрать прямой `url` с необязательным `bearer_token` или `basic_auth` либо `grafana` + `datasource_uid` со ссылкой на существующее подключение вида `grafana`. При ошибке сохранение отклоняется. В режиме конфига бот MUST прервать старт и назвать запись. Токены и пароли MUST маскироваться в логе конфига.

#### Scenario: Оба варианта сразу
- **WHEN** у записи заданы и `url`, и `grafana`
- **THEN** бот не стартует и в ошибке есть имя записи

#### Scenario: Ссылка на несуществующую Grafana
- **WHEN** запись ссылается на `grafana: "ops"`, а подключения `ops` вида `grafana` нет
- **THEN** ошибка содержит оба имени

#### Scenario: Маскирование секретов
- **WHEN** конфиг выводится в лог
- **THEN** `token`, `bearer_token` и пароль `basic_auth` не видны в открытом виде

### Requirement: Доступ через Grafana
Источник вида `prometheus` с полями `grafana` и `datasource_uid` SHALL запрашиваться через datasource proxy Grafana из подключения вида `grafana` с этим именем, с её токеном. Результат SHALL быть таким же, как при прямом доступе.

#### Scenario: Запрос через proxy
- **WHEN** источник описан как `{grafana: "ops", datasource_uid: "abc"}`
- **THEN** запрос уходит на `<url ops>/api/datasources/proxy/uid/abc/api/v1/query` с токеном подключения Grafana `ops`
