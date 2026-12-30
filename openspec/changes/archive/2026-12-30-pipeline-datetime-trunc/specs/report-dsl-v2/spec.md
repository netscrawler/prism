## ADDED Requirements

### Requirement: Проверка настроек начала периода
Валидатор SHALL проверять xf.dt.trunc по схеме компонента и правилам выбора таблицы прямого входа.

#### Scenario: Неверный вход
- **WHEN** table отсутствует среди известных выходов родителя или не указано поле column
- **THEN** проверка указывает соответственно на properties/table или properties/column

#### Scenario: Неверный период
- **WHEN** задан unit=decade
- **THEN** проверка отклоняет описание с указателем на properties/unit
