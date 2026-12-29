## ADDED Requirements

### Requirement: Компонент извлечения части даты
Каталог SHALL предоставлять xf.dt.extract в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства извлечения
- **WHEN** редактор запрашивает схему xf.dt.extract
- **THEN** обязательны table и column, необязательны unit, output_column и output
- **AND** unit допускает year, quarter, month, week, day, hour, minute, second, dayofweek, isodow, dayofyear и epoch, по умолчанию day
