# Spec Delta

## ADDED Requirements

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

## REMOVED Requirements

### Requirement: Источник запроса типа http
**Reason**: Именованные подключения хранятся в PostgreSQL. Прямой URL внутри отчёта поддерживается.
