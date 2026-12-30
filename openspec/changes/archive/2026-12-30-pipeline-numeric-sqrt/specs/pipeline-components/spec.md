# Spec Delta

## ADDED Requirements

### Requirement: Компонент квадратного корня
Каталог SHALL предоставлять «Квадратный корень» (xf.num.sqrt) в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства квадратного корня
- **WHEN** редактор запрашивает схему xf.num.sqrt
- **THEN** обязательны table и column, необязательны output_column и output
