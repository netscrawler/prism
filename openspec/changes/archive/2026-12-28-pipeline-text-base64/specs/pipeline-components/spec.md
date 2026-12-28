# Spec Delta

## ADDED Requirements

### Requirement: Base64 в каталоге
Реестр SHALL описывать xf.text.base64 как преобразование без подключения с одним обязательным входом и одной выходной таблицей.

#### Scenario: Схема v2
- **WHEN** редактор запрашивает каталог и схему
- **THEN** обязательны имена table и column, необязательны имя output_column и режим mode
- **AND** mode допускает только encode и decode, по умолчанию encode
- **AND** схема запрещает посторонние свойства
