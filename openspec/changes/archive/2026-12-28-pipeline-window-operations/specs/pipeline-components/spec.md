# Spec Delta

## ADDED Requirements

### Requirement: Оконные операции над строками в каталоге
Реестр SHALL описывать xf.rownum, xf.rank, xf.denserank, xf.ntile, xf.lead, xf.lag, xf.first и xf.last без подключения, с одним обязательным входом и одной выходной таблицей. Нужны непустые имена table и output_column и непустой order_by по правилам xf.sort. Необязательный group_by содержит уникальные непустые имена полей. Дополнительные свойства запрещены на всех уровнях.

#### Scenario: Свойства выбранной операции
- **WHEN** редактор запрашивает схему узла
- **THEN** только xf.lead, xf.lag, xf.first и xf.last требуют непустое имя column
- **AND** только xf.lead и xf.lag требуют целое offset от 0 до 100 000 с начальным значением 1
- **AND** только xf.ntile требует целое buckets от 1 до 100 000 с начальным значением 4
