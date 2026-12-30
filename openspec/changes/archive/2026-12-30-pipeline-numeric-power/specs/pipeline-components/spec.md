# Spec Delta

## ADDED Requirements

### Requirement: Компонент возведения в степень
Каталог SHALL предоставлять «Возведение в степень» (xf.num.power) в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства возведения в степень
- **WHEN** редактор запрашивает схему xf.num.power
- **THEN** обязательны table и column, необязательны exponent, output_column и output
- **AND** exponent задаётся числом, отсутствие свойства означает показатель 2
