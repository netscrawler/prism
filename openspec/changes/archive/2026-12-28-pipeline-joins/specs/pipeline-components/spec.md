## ADDED Requirements

### Requirement: Соединения по ключам в каталоге
Каталог SHALL описывать xf.join, xf.lookup, xf.semi и xf.anti как преобразования с двумя входами и одной выходной таблицей. Стороны задают свойства left_table и right_table, а keys содержит непустой список пар left и right.

#### Scenario: Виды соединения
- **WHEN** редактор запрашивает схемы соединений
- **THEN** только xf.join требует и принимает join_type со значением inner, left, right или full
- **AND** xf.lookup описывает левое соединение, xf.semi и xf.anti отбирают строки слева по наличию и отсутствию совпадений
