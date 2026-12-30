## ADDED Requirements

### Requirement: Компонент начала интервала
Каталог SHALL предоставлять xf.dt.bin в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства интервала
- **WHEN** редактор запрашивает схему xf.dt.bin
- **THEN** обязательны table и column, необязательны count, unit, output_column и output
- **AND** count принимает целые числа от 1 до 100000000 включительно, по умолчанию 5
- **AND** unit допускает только second, minute, hour и day, по умолчанию minute
