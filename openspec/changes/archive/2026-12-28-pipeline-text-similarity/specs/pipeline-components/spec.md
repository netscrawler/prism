# Spec Delta

## ADDED Requirements

### Requirement: Сходство строк в каталоге
Реестр SHALL описывать xf.text.similarity как преобразование без подключения с одним обязательным входом и одной выходной таблицей.

#### Scenario: Схема параметров
- **WHEN** редактор запрашивает каталог и схему v2
- **THEN** обязательны имена table, left_column и right_column, необязательны algorithm и имя нового поля output_column
- **AND** algorithm допускает только levenshtein, damerau_levenshtein, jaccard и jaro_winkler, по умолчанию levenshtein
- **AND** схема запрещает посторонние свойства
