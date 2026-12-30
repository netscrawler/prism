## ADDED Requirements

### Requirement: Компонент преобразования часового пояса
Каталог SHALL предоставлять xf.dt.tz в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства узла
- **WHEN** редактор запрашивает схему xf.dt.tz
- **THEN** обязательны table, column и строка timezone с именем часового пояса, необязательны output_column и output
