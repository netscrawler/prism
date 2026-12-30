# Spec Delta

## ADDED Requirements

### Requirement: Проверка настроек преобразования времени Unix
Валидатор SHALL проверять xf.dt.epoch по схеме компонента и правилам выбора таблицы прямого входа.

#### Scenario: Неизвестное направление
- **WHEN** mode равен milliseconds
- **THEN** проверка отклоняет описание с указателем на properties/mode

#### Scenario: Чужая таблица
- **WHEN** table отсутствует среди известных выходов родителя
- **THEN** проверка указывает на properties/table
