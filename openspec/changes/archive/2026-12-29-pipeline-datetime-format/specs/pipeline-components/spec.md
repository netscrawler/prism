## ADDED Requirements

### Requirement: Компонент форматирования даты и времени
Каталог SHALL предоставлять xf.dt.format в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства преобразования
- **WHEN** редактор запрашивает схему xf.dt.format
- **THEN** обязательны table и column, необязательны format, output_column и output
- **AND** format допускает %Y-%m-%d по умолчанию, %d.%m.%Y, %d/%m/%Y, %Y-%m-%d %H:%M:%S, %Y-%m-%dT%H:%M:%S%z и %Y-%m-%d %H:%M:%S%z
