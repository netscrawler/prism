# http-collector Specification

## Purpose
Позволяет собирать в отчёты данные из HTTP API в форматах JSON, NDJSON, CSV, XML, XLSX, YAML или text. Источник задаётся сохранённым подключением или напрямую в DSL отчёта.

## Requirements

### Requirement: Опции запроса
Свойство `options` узла `src.http` SHALL задавать `headers` (объект строк), `format`, `root`, `delimiter`, `sheet`, `auth` (`bearer`, `basic` или `header`), `auth_header`, `timeout`. Опции узла SHALL перекрывать значения из подключения; заголовки SHALL объединяться с перекрытием по имени. Неизвестный ключ или значение `format`/`auth` вне списка MUST отклоняться при проверке описания отчёта.

#### Scenario: Перекрытие заголовка
- **WHEN** в подключении `headers: {Accept: text/csv}`, в options узла `{"headers": {"Accept": "application/json"}}`
- **THEN** запрос уходит с `Accept: application/json`

#### Scenario: Неизвестная опция
- **WHEN** в ЛК сохраняют отчёт с узлом `src.http` и options `{"fromat": "csv"}`
- **THEN** проверка отчёта завершается ошибкой с путём к `fromat`, отчёт не сохраняется

### Requirement: Авторизация из секрета
Если у узла `src.http` задано свойство `secret`, его расшифрованное значение SHALL использоваться для авторизации по `options.auth`: `bearer` — `Authorization: Bearer <значение>`, `basic` — значение в формате `user:password`, `header` — заголовок `options.auth_header` со значением. Секрет узла SHALL перекрывать авторизацию из подключения. Если `secret` задан, а `auth` нет, SHALL использоваться `bearer`.

#### Scenario: Bearer из секрета
- **WHEN** узел `secret = billing_token` (значение `t0k`), options без `auth`
- **THEN** запрос уходит с `Authorization: Bearer t0k`

#### Scenario: Ключ в своём заголовке
- **WHEN** options `{"auth": "header", "auth_header": "X-Api-Key"}`, секрет `k3y`
- **THEN** запрос уходит с `X-Api-Key: k3y` и без `Authorization`

#### Scenario: Секрет не найден
- **WHEN** узел ссылается на секрет, которого нет, или `PRISM_SECRETS_KEY` не задан
- **THEN** узел завершается ошибкой `source_failed` с именем секрета, запрос не отправляется

### Requirement: Формат ответа
Формат ответа SHALL определяться по `options.format` (`json`, `ndjson`, `csv`, `xml`, `xlsx`, `yaml`, `text`), а если он не задан — по `Content-Type` по таблице из сценария «Соответствие Content-Type». Неизвестный формат MUST давать ошибку с полученным `Content-Type`.

#### Scenario: Соответствие Content-Type
- **WHEN** `format` не задан, а `Content-Type` ответа — `application/json` / `application/x-ndjson` / `text/csv` или `application/csv` / `application/xml` или `text/xml` / `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet` / `application/yaml`, `application/x-yaml` или `text/yaml` / `text/plain`
- **THEN** тело разбирается как json / ndjson / csv / xml / xlsx / yaml / text соответственно

#### Scenario: Формат из Content-Type
- **WHEN** ответ `Content-Type: text/csv; charset=utf-8`, `format` не задан
- **THEN** тело разбирается как CSV

#### Scenario: Формат перекрыт
- **WHEN** ответ `Content-Type: application/octet-stream`, `options.format = json`
- **THEN** тело разбирается как JSON

#### Scenario: Неизвестный тип
- **WHEN** ответ `Content-Type: text/html`, `format` не задан
- **THEN** сбор завершается ошибкой, содержащей `text/html`

### Requirement: Форма строк из JSON
Для json SHALL браться значение по `options.root` (ключи через точку; без `root` — весь документ). Массив SHALL давать по строке на элемент, объект — одну строку. Вложенные объекты SHALL разворачиваться в колонки через точку, массивы объектов — с индексом, как у коллектора zabbix. Скаляр SHALL давать строку `{value: <скаляр>}`. Отсутствующий `root` MUST давать ошибку с путём.

#### Scenario: Массив по root
- **WHEN** ответ `{"data": {"items": [{"id": 1, "user": {"name": "a"}}]}}`, `root = data.items`
- **THEN** результат — одна строка `{id: 1, user.name: "a"}`

#### Scenario: Массив скаляров
- **WHEN** ответ `[1, 2]`
- **THEN** результат — строки `{value: 1}` и `{value: 2}`

#### Scenario: Нет root
- **WHEN** `root = data.rows`, в ответе нет ключа `rows`
- **THEN** сбор завершается ошибкой, содержащей `data.rows`

### Requirement: Форма строк из NDJSON и CSV
Для ndjson каждая непустая строка тела SHALL разбираться как JSON-объект и давать одну строку результата по тем же правилам. Для csv первая строка SHALL быть заголовком с именами колонок, BOM в начале SHALL отбрасываться, разделитель — `options.delimiter` (по умолчанию `,`), значения SHALL оставаться строками. Строка с другим числом полей MUST давать ошибку с номером строки.

#### Scenario: CSV с BOM и точкой с запятой
- **WHEN** тело `﻿date;count\n2026-10-01;5\n`, `delimiter = ;`
- **THEN** результат — одна строка `{date: "2026-10-01", count: "5"}`

#### Scenario: NDJSON
- **WHEN** тело `{"a":1}\n\n{"a":2}\n`
- **THEN** результат — строки `{a: 1}` и `{a: 2}`

### Requirement: Форма строк из YAML
YAML SHALL разбираться по тем же правилам, что JSON: `root`, массив → строки, объект → одна строка с развёрнутыми вложенными объектами, скаляр → `{value: ...}`. Берётся первый документ.

#### Scenario: YAML-список
- **WHEN** тело `items:\n  - id: 1\n    tags: {env: prod}\n`, `root = items`
- **THEN** результат — одна строка `{id: 1, tags.env: "prod"}`

### Requirement: Строки из XML
Для xml `root` SHALL задавать путь имён элементов от корневого элемента документа (`rss.channel.item`); каждый элемент, совпавший с полным путём, SHALL давать одну строку. Без `root` строками SHALL быть дочерние элементы корневого. Префиксы пространств имён SHALL отбрасываться. Путь `root`, не найденный в документе, MUST давать ошибку с путём.

#### Scenario: Нет root в XML
- **WHEN** `root = rss.feed.item`, в документе нет `feed`
- **THEN** сбор завершается ошибкой, содержащей `rss.feed.item`

### Requirement: Колонки из XML-элемента
Атрибуты элемента строки SHALL давать колонки `@<имя>`, дочерние элементы — колонки по имени (вложенные — через точку, повторяющиеся — с индексом), текст элемента без дочерних и атрибутов — значение колонки, текст элемента с дочерними или атрибутами — колонка `#text`. Все значения — строки.

#### Scenario: RSS
- **WHEN** тело `<rss><channel><item id="1"><title>A</title></item><item id="2"><title>B</title></item></channel></rss>`, `root = rss.channel.item`
- **THEN** результат — строки `{@id: "1", title: "A"}` и `{@id: "2", title: "B"}`

#### Scenario: Повторяющиеся дочерние
- **WHEN** элемент строки `<row><tag>a</tag><tag>b</tag></row>`
- **THEN** строка `{tag.0: "a", tag.1: "b"}`

### Requirement: Форма строк из XLSX и текста
Для xlsx SHALL читаться лист `options.sheet`, а без него — первый лист; первая строка — заголовок, значения — строки в том виде, в каком их показывает Excel; пустые строки пропускаются. Несуществующий лист MUST давать ошибку с его именем. Для text каждая непустая строка тела SHALL давать строку `{line: <текст строки без \r>}`.

#### Scenario: Лист по имени
- **WHEN** ответ — xlsx с листами `Summary` и `Data`, `options.sheet = Data`, в `Data` строки `date,count` и `2026-10-01,5`
- **THEN** результат — одна строка `{date: "2026-10-01", count: "5"}`

#### Scenario: Нет листа
- **WHEN** `options.sheet = Nope`, такого листа нет
- **THEN** сбор завершается ошибкой, содержащей `Nope`

#### Scenario: Текст
- **WHEN** тело `a\r\n\nb\n`, `format = text`
- **THEN** результат — строки `{line: "a"}` и `{line: "b"}`

### Requirement: Ошибки и лимиты ответа
Ответ с кодом вне 2xx MUST давать ошибку с кодом и не более чем первыми 512 байтами тела. Тело больше 50 МБ MUST давать ошибку, а не обрезанный результат. Редирект на другой хост или со сменой схемы MUST не выполняться. Разбор MUST давать ошибку, а не ронять процесс, на XML глубже 1000 уровней и на xlsx, распакованный размер которого больше 50 МБ. Значение секрета MUST не попадать в текст ошибки и в лог, даже если сервер вернул его в теле.

#### Scenario: 500 от API
- **WHEN** API отвечает `500` с телом `internal error`
- **THEN** сбор завершается ошибкой, содержащей `500` и `internal error`

#### Scenario: Токен в теле ошибки
- **WHEN** API отвечает `401` с телом `bad token t0k`, а `t0k` — значение секрета карточки
- **THEN** в тексте ошибки и в логе вместо `t0k` стоит `***`

#### Scenario: Слишком большой ответ
- **WHEN** тело ответа больше 50 МБ
- **THEN** сбор завершается ошибкой о превышении лимита, строки не возвращаются

#### Scenario: Редирект https→http
- **WHEN** источник `https://api.example.com` отвечает `302` на `http://api.example.com/x`
- **THEN** редирект не выполняется, сбор завершается ошибкой со статусом `302`, секрет не уходит по http

#### Scenario: Глубокий XML
- **WHEN** тело — XML с 100000 вложенных элементов
- **THEN** сбор завершается ошибкой о глубине, процесс бота продолжает работать

#### Scenario: xlsx-бомба
- **WHEN** тело — xlsx меньше 50 МБ, распакованный размер которого больше 50 МБ
- **THEN** сбор завершается ошибкой, процесс бота продолжает работать

### Requirement: http в Lua
Lua-скрипты SHALL вызывать коллектор как `collector.http.collect(target, query, params, options)`, где `options` — необязательная таблица с теми же ключами, что колонка `options`. Секреты из БД MUST быть недоступны из Lua: ключ `secret` в `options` MUST давать ошибку.

#### Scenario: Вызов из Lua
- **WHEN** скрипт вызывает `collector.http.collect("billing", "/api/items", {}, {root = "data"})`
- **THEN** скрипт получает строки из `data` ответа источника `billing`

#### Scenario: Секрет из Lua
- **WHEN** скрипт передаёт `options = {secret = "billing_token"}`
- **THEN** вызов возвращает `nil, <ошибка>`, запрос не отправляется

### Requirement: Источник запроса src.http
Для узла `src.http` с полем `connection` настройки SHALL читаться из подключения вида `http` в PostgreSQL. URL строится из `base_url` подключения и пути `query`. Без `connection` свойство `card_uuid` MUST быть абсолютным HTTP(S) URL без userinfo. Запрос SHALL выполняться методом GET с `params` узла в query string.

#### Scenario: Именованный источник
- **WHEN** узел ссылается на подключение `billing` и задаёт путь `/api/items`
- **THEN** запрос использует базовый адрес, авторизацию, заголовки и таймаут подключения

#### Scenario: Прямой URL
- **WHEN** узел без подключения задаёт абсолютный HTTPS URL в `card_uuid`
- **THEN** запрос отправляется на этот URL

#### Scenario: Отсутствует абсолютный URL
- **WHEN** узел без подключения задаёт `card_uuid: billing`
- **THEN** отчет отклоняется при валидации

### Requirement: Исполнение со связанным HTTP-секретом
Узел src.http без явного секрета SHALL применять связанный секрет подключения для Bearer, Basic или указанного заголовка. Явный secret узла MUST иметь приоритет. Авторизация прямых URL и прежних подключений остаётся прежней. Несовместимый хост или порт MUST останавливать запрос до отправки.

#### Scenario: Общая авторизация
- **WHEN** подключение ссылается на именованный секрет и узел не задаёт свой
- **THEN** запрос передаёт только выбранный вариант авторизации, в Basic разбирает значение как user:password

#### Scenario: Явный секрет
- **WHEN** узел задаёт собственный secret поверх подключения с другим секретом
- **THEN** передаётся только секрет узла по его правилам, без options.auth применяется Bearer

#### Scenario: Другой адрес редиректа
- **WHEN** сервер перенаправляет запрос на другую схему, хост или порт
- **THEN** запрос к новому назначению не выполняется и реквизиты туда не передаются
