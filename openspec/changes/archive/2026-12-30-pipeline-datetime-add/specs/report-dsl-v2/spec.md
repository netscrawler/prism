## ADDED Requirements

### Requirement: Проверка настроек сдвига даты
Валидатор SHALL проверять xf.dt.add по схеме компонента и правилам выбора таблицы прямого входа.

#### Scenario: Неверный вход
- **WHEN** table отсутствует среди известных выходов родителя или не указано поле column
- **THEN** проверка указывает соответственно на properties/table или properties/column

#### Scenario: Неверный интервал
- **WHEN** amount задан дробью, выходит за допустимые границы либо для unit выбрана недопустимая единица, включая dayofweek, isodow, dayofyear и epoch
- **THEN** проверка отклоняет описание с указателем соответственно на properties/amount или properties/unit
