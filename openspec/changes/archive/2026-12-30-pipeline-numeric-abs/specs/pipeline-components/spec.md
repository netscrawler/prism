# Spec Delta

## ADDED Requirements

### Requirement: Компонент модуля числа
Каталог SHALL предоставлять «Модуль числа» (xf.num.abs) в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства модуля числа
- **WHEN** редактор запрашивает схему xf.num.abs
- **THEN** обязательны table и column, необязательны output_column и output
