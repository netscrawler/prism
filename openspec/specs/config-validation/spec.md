# config-validation Specification

## Purpose

Не даёт боту стартовать с неполным конфигом: ошибки в настройках видны сразу при запуске, а не при первой отправке отчёта по расписанию.

## Requirements

### Requirement: Проверка при старте
Бот MUST NOT стартовать, если конфиг не проходит проверку. Сообщение об ошибке SHALL перечислять все найденные проблемы разом, каждую с yaml-путём поля.

#### Scenario: Две ошибки
- **WHEN** не задан токен Telegram, а в секции `smtp` задан `host`, но не задан `email`
- **THEN** бот завершается с ошибкой, где упомянуты `telegram.telegram_token` и `smtp.email`

### Requirement: Обязательные поля включённых секций
Необязательная секция SHALL считаться включённой, если задано её ключевое поле (адрес сервера, url или флаг `enabled`). У включённой секции MUST быть заданы поля, без которых она не работает. Выключенная секция MUST NOT проверяться. Токен Telegram и подключение к основной БД обязательны всегда.

#### Scenario: SMB не используется
- **WHEN** `smb.active` равен `false`, а логин и пароль не заданы
- **THEN** проверка проходит

#### Scenario: Max включён без токена
- **WHEN** `max.max_enabled: true`, а `max.max_token` пустой
- **THEN** бот не стартует с ошибкой про `max.max_token`

### Requirement: Та же проверка в CLI
Команда `sbot config validate` SHALL выполнять ту же проверку, что и старт бота, и выводить тот же список ошибок.

#### Scenario: Проверка без запуска
- **WHEN** `sbot config validate -config config.yaml` на конфиге без токена Telegram
- **THEN** команда завершается с ненулевым кодом и ошибкой про `telegram.telegram_token`

### Requirement: Секция личного кабинета
При `web.enabled=true` конфиг MUST содержать `web.public_origin` (абсолютный URL со схемой и хостом, без пути), а каждый элемент `web.trusted_proxies` MUST быть корректным CIDR. Невалидные значения MUST NOT заменяться значениями по умолчанию. При `web.enabled=false` секция не проверяется.

#### Scenario: ЛК без origin
- **WHEN** `web.enabled: true`, а `web.public_origin` пустой
- **THEN** бот не стартует с ошибкой про `web.public_origin`

#### Scenario: Неверный CIDR
- **WHEN** `web.trusted_proxies: ["10.0.0.0/33"]`
- **THEN** проверка падает с ошибкой про `web.trusted_proxies`
