# Spec Delta

## ADDED Requirements

### Requirement: Компонент округления чисел
Каталог SHALL предоставлять xf.num.round в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства округления
- **WHEN** редактор запрашивает схему xf.num.round
- **THEN** обязательны table и column, необязательны decimals, output_column и output
- **AND** decimals принимает целое число от −18 до 18 включительно, по умолчанию 0
