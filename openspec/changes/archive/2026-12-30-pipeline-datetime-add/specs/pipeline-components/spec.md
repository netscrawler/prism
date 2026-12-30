## ADDED Requirements

### Requirement: Компонент сдвига даты
Каталог SHALL предоставлять xf.dt.add в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства сдвига
- **WHEN** редактор запрашивает схему xf.dt.add
- **THEN** обязательны table и column, необязательны amount, unit, output_column и output
- **AND** amount допускает целые числа от -2147483647 до 2147483647 включительно, по умолчанию 1
- **AND** unit допускает только year, quarter, month, week, day, hour, minute и second, по умолчанию day
