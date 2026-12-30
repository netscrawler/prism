## ADDED Requirements

### Requirement: Компонент начала периода
Каталог SHALL предоставлять xf.dt.trunc в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства усечения
- **WHEN** редактор запрашивает схему xf.dt.trunc
- **THEN** обязательны table и column, необязательны unit, output_column и output
- **AND** unit допускает только year, quarter, month, week, day, hour, minute, second, dayofweek, isodow, dayofyear и epoch, по умолчанию day
