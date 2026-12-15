# zabbix-collector Specification

## Purpose
Позволяет собирать в отчёты данные, доступные через методы чтения API Zabbix (`*.get`). Источники задаются сохранёнными подключениями Zabbix.

## Requirements

### Requirement: Запрос типа zabbix
Узел `src.zabbix` SHALL выполняться в Zabbix подключения из поля `connection` узла. Свойство `query` SHALL содержать JSON-объект с ключами `method` и `params`, которые передаются в JSON-RPC вызов Zabbix. Результат SHALL становиться типизированной таблицей узла с именем `output`.

#### Scenario: Неизвестный Zabbix
- **WHEN** подключение из `connection` недоступно при исполнении
- **THEN** узел завершается ошибкой `source_failed` с именем подключения и запуск останавливается

#### Scenario: Некорректный query
- **WHEN** `query` не является JSON-объектом или содержит ключ, отличный от `method` и `params`
- **THEN** описание не проходит проверку свойств узла, запрос в Zabbix не отправляется

### Requirement: Только методы чтения
Коллектор MUST отправлять в Zabbix только методы вида `<сервис>.get`, где сервис состоит из строчных латинских букв, а точка в имени ровно одна. Любой другой метод MUST отклоняться ошибкой с именем метода до отправки запроса.

#### Scenario: Метод записи
- **WHEN** `query = {"method": "host.delete", "params": ["10084"]}`
- **THEN** сбор завершается ошибкой, содержащей `host.delete`, и в Zabbix не уходит ни одного запроса

#### Scenario: Метод записи под видом .get
- **WHEN** `query = {"method": "host.delete.get", "params": ["10084"]}`
- **THEN** сбор завершается ошибкой, содержащей `host.delete.get`, и в Zabbix не уходит ни одного запроса (Zabbix выполнил бы его как `host.delete`)

#### Scenario: Метод чтения
- **WHEN** `query = {"method": "problem.get", "params": {"severities": [4, 5]}}`
- **THEN** в Zabbix уходит вызов `problem.get` с этими params

### Requirement: Подстановка параметров
Плейсхолдеры `${name}` в строковых значениях `params` запроса SHALL заменяться значениями из params отчёта. Подставленное значение MUST оставаться частью той же JSON-строки и не может изменить структуру запроса. Плейсхолдер без значения MUST давать ошибку с его именем.

#### Scenario: Подстановка в строку
- **WHEN** `query.params = {"groupids": ["${group}"]}` и params = `{"group": "15"}`
- **THEN** в Zabbix уходит `{"groupids": ["15"]}`

#### Scenario: Кавычки в значении
- **WHEN** `query.params = {"search": {"name": "${q}"}}` и params = `{"q": "a\", \"x\": \"1"}`
- **THEN** в Zabbix уходит `search.name`, равный строке `a", "x": "1`, а новых ключей в запросе нет

#### Scenario: Нет значения
- **WHEN** в query есть `${host}`, а в params ключа `host` нет
- **THEN** сбор завершается ошибкой с именем `host`

### Requirement: Форма результата
Каждый элемент массива `result` SHALL давать одну строку. Вложенные объекты SHALL разворачиваться в колонки с ключами через точку, массивы объектов — с индексом (`hosts.0.host`). Скалярный результат или скалярный элемент массива SHALL давать строку `{result: <значение>}`. Значения SHALL передаваться так, как их вернул Zabbix, без перевода.

#### Scenario: Вложенные хосты и теги
- **WHEN** Zabbix возвращает `[{"eventid": "1", "severity": "4", "hosts": [{"host": "db1"}], "tags": [{"tag": "svc", "value": "api"}]}]`
- **THEN** результат — одна строка `{eventid: "1", severity: "4", hosts.0.host: "db1", tags.0.tag: "svc", tags.0.value: "api"}`

#### Scenario: countOutput
- **WHEN** Zabbix возвращает `"result": "42"`
- **THEN** результат — одна строка `{result: "42"}`

### Requirement: Ошибки ответа
Ответ Zabbix с объектом `error` MUST завершать запрос ошибкой с именем Zabbix, `message` и `data` из ответа. HTTP-статус вне 2xx или неразбираемое тело MUST завершать запрос ошибкой с HTTP-статусом и началом тела. Токен MUST не попадать в текст ошибки.

#### Scenario: Ошибка JSON-RPC
- **WHEN** Zabbix отвечает `{"error": {"code": -32602, "message": "Invalid params.", "data": "Invalid parameter \"/\": unexpected parameter \"foo\"."}}` на вызов `problem.get`
- **THEN** сбор завершается ошибкой, содержащей `Invalid params.` и `unexpected parameter`

#### Scenario: HTTP 502
- **WHEN** фронтенд Zabbix отвечает 502 с HTML-телом
- **THEN** сбор завершается ошибкой, содержащей `502`

### Requirement: Вызов из Lua
Lua-скрипты SHALL вызывать коллектор как `collector.zabbix.collect(name, query, params)`, где `name` — имя подключения вида `zabbix`, а `query` — JSON-строка того же формата, что поле `query`, с той же логикой, что у запроса `zabbix`. Функция SHALL быть доступна только при наличии хотя бы одного подключения вида `zabbix` и возвращать `rows, nil` или `nil, err`.

#### Scenario: Нет секции zabbix
- **WHEN** нет ни одного подключения вида `zabbix`
- **THEN** в Lua `collector.zabbix` равен nil

### Requirement: Хранение подключений Zabbix
Источники Zabbix SHALL описываться подключениями вида `zabbix` в PostgreSQL с полями `url`, `token` и `timeout` (по умолчанию 30s). Запись без URL или токена MUST отклоняться. Токен передаётся как Bearer и MUST маскироваться в логах и ошибках.

#### Scenario: Нет токена
- **WHEN** сохраняется подключение Zabbix без токена
- **THEN** сохранение отклоняется
