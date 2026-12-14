# Spec Delta

## MODIFIED Requirements

### Requirement: Источник запроса типа http
Для узла `src.http` с полем `connection` URL SHALL строиться как `base_url` подключения + свойство `query` (путь), а авторизация, заголовки и таймаут SHALL браться из подключения. Без `connection` свойство `card_uuid` MUST быть абсолютным `http://` или `https://` URL без userinfo и используется как есть. Запрос SHALL выполняться методом GET; `params` узла SHALL добавляться в query string.

#### Scenario: Источник из конфига
- **WHEN** подключение `billing` с `base_url = https://billing.local`, узел `connection: billing`, `query: /api/items`, params `{"from": "2026-10-01"}`
- **THEN** уходит `GET https://billing.local/api/items?from=2026-10-01` с авторизацией из подключения `billing`

#### Scenario: URL из БД
- **WHEN** узел без `connection` с `card_uuid = https://api.example.com/v1/stats`
- **THEN** уходит `GET https://api.example.com/v1/stats`

#### Scenario: Не URL и не имя из конфига
- **WHEN** у узла нет `connection`, а `card_uuid = billingg`
- **THEN** описание не проходит проверку, запрос не отправляется

### Requirement: Авторизация из секрета
Если у узла `src.http` задано свойство `secret`, его расшифрованное значение SHALL использоваться для авторизации по `options.auth`: `bearer` — `Authorization: Bearer <значение>`, `basic` — значение в формате `user:password`, `header` — заголовок `options.auth_header` со значением. Секрет узла SHALL перекрывать авторизацию из подключения. Если `secret` задан, а `auth` нет, SHALL использоваться `bearer`.

#### Scenario: Bearer из секрета
- **WHEN** узел `secret = billing_token` (значение `t0k`), options без `auth`
- **THEN** запрос уходит с `Authorization: Bearer t0k`

#### Scenario: Ключ в своём заголовке
- **WHEN** options `{"auth": "header", "auth_header": "X-Api-Key"}`, секрет `k3y`
- **THEN** запрос уходит с `X-Api-Key: k3y` и без `Authorization`

#### Scenario: Секрет не найден
- **WHEN** узел ссылается на секрет, которого нет, или `SECRETS_KEY` не задан
- **THEN** узел завершается ошибкой `source_failed` с именем секрета, запрос не отправляется

### Requirement: Опции запроса
Свойство `options` узла `src.http` SHALL задавать `headers` (объект строк), `format`, `root`, `delimiter`, `sheet`, `auth` (`bearer`, `basic` или `header`), `auth_header`, `timeout`. Опции узла SHALL перекрывать значения из подключения; заголовки SHALL объединяться с перекрытием по имени. Неизвестный ключ или значение `format`/`auth` вне списка MUST отклоняться при проверке описания отчёта.

#### Scenario: Перекрытие заголовка
- **WHEN** в подключении `headers: {Accept: text/csv}`, в options узла `{"headers": {"Accept": "application/json"}}`
- **THEN** запрос уходит с `Accept: application/json`

#### Scenario: Неизвестная опция
- **WHEN** отчёт применяется через `ctl apply` с узлом `src.http` и options `{"fromat": "csv"}`
- **THEN** проверка отчёта завершается ошибкой с путём к `fromat`, отчёт не сохраняется
