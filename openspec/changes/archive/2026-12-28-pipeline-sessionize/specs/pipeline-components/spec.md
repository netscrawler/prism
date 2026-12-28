# Spec Delta

## ADDED Requirements

### Requirement: Сессии событий в каталоге
Реестр SHALL описывать xf.sessionize без подключения с одним обязательным входом и одной выходной таблицей. Обязательны имена table и time_column и положительное конечное число gap. Допускаются дробные значения gap. Группировка group_by необязательна и содержит уникальные имена полей. Неизвестные свойства запрещены.

#### Scenario: Схема свойств
- **WHEN** редактор запрашивает схему xf.sessionize
- **THEN** начальный порог равен 30, gap_unit допускает seconds, minutes и hours, по умолчанию minutes
- **AND** session_column по умолчанию равно session_id, логическое emit_seq включено по умолчанию, seq_column по умолчанию равно session_seq
