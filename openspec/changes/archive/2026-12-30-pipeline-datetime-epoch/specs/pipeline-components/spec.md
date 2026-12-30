# Spec Delta

## ADDED Requirements

### Requirement: Компонент преобразования времени Unix
Каталог SHALL предоставлять xf.dt.epoch в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства преобразования
- **WHEN** редактор запрашивает схему xf.dt.epoch
- **THEN** обязательны table и column, необязательны mode, output_column и output
- **AND** mode допускает только to (в секунды Unix, по умолчанию) и from (из секунд Unix)
