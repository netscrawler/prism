## ADDED Requirements

### Requirement: Смена типов полей в каталоге
Реестр SHALL описывать `xf.cast` без подключения с одним входом и одним выходом. Обязательны непустые `table` и массив `casts` хотя бы с одним правилом. Правило содержит непустое имя `column`, цель `target_type` из string, int32, int64, float32, float64, bool, date, timestamp, decimal, json и необязательные `format`, `rounding`. Узел и правило допускают `on_error` со строкой `null` либо `fail`. Иные свойства запрещены.

#### Scenario: Общая схема смены типов
- **WHEN** редактор получает каталог и схему v2
- **THEN** оба контракта принимают `{"table":"orders","casts":[{"column":"amount","target_type":"decimal","rounding":"half_away"}]}` и отклоняют пустой список, неизвестный тип и произвольный SQL
