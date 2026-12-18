## MODIFIED Requirements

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
