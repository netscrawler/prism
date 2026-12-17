## MODIFIED Requirements

### Requirement: Секция личного кабинета
При `web.enabled=true` конфиг MUST содержать `web.public_origin` (абсолютный URL со схемой и хостом, без пути), а каждый элемент `web.trusted_proxies` MUST быть корректным CIDR. Невалидные значения MUST NOT заменяться значениями по умолчанию. При `web.enabled=false` секция не проверяется.

#### Scenario: ЛК без origin
- **WHEN** `web.enabled: true`, а `web.public_origin` пустой
- **THEN** бот не стартует с ошибкой про `web.public_origin`

#### Scenario: Неверный CIDR
- **WHEN** `web.trusted_proxies: ["10.0.0.0/33"]`
- **THEN** проверка падает с ошибкой про `web.trusted_proxies`
