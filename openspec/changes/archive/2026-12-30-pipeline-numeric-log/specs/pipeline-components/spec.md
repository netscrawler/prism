# Spec Delta

## ADDED Requirements

### Requirement: Компонент логарифма
Каталог SHALL предоставлять «Логарифм» (xf.num.log) в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства логарифма
- **WHEN** редактор запрашивает схему xf.num.log
- **THEN** обязательны table и column, необязательны base, output_column и output
- **AND** base задаётся числом, отсутствие свойства означает натуральный логарифм
