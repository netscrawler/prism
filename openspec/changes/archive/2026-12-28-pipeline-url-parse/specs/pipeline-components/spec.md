# Spec Delta

## ADDED Requirements

### Requirement: Разбор URL в каталоге
Реестр SHALL описывать xf.url.parse как преобразование без подключения с одним обязательным входом и одной выходной таблицей.

#### Scenario: Схема v2
- **WHEN** редактор запрашивает каталог и схему
- **THEN** обязательны имена table и column, необязательны имя нового поля output_column и часть URL kind
- **AND** kind допускает только scheme, host, port, path, query и fragment, по умолчанию host
- **AND** схема запрещает посторонние свойства
