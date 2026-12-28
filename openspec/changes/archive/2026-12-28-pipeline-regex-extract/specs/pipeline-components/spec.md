# Spec Delta

## ADDED Requirements

### Requirement: Извлечение по регулярному выражению в каталоге
Реестр SHALL описывать xf.regex.extract как преобразование без подключения с одним обязательным входом и одной выходной таблицей.

#### Scenario: Схема v2
- **WHEN** редактор запрашивает каталог и схему
- **THEN** обязательны имена table и column и строка pattern, необязательны имя output_column, целое group_index от 0 до 9 с умолчанием 0 и строка group_names
- **AND** pattern и group_names при наличии содержат от 1 до 1024 кодовых точек Unicode без NUL, посторонние свойства запрещены
