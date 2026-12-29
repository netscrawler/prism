## ADDED Requirements

### Requirement: Компонент разности дат
Каталог SHALL предоставлять xf.dt.diff в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства разности дат
- **WHEN** редактор запрашивает схему xf.dt.diff
- **THEN** обязательны table, start_column и end_column, необязательны unit, output_column и output
- **AND** unit допускает year, quarter, month, week, day, hour, minute, second, dayofweek, isodow, dayofyear и epoch, по умолчанию day
- **AND** имя нового поля по умолчанию date_diff
