# Spec Delta

## ADDED Requirements

### Requirement: Компонент остатка от деления
Каталог SHALL предоставлять xf.num.mod «Остаток от деления» в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства остатка от деления
- **WHEN** редактор запрашивает схему xf.num.mod
- **THEN** обязательны table, column и divisor, необязательны on_precision_loss, output_column и output
- **AND** divisor задаётся строкой с ненулевой десятичной константой
- **AND** on_precision_loss допускает stop и round, по умолчанию stop
