## ADDED Requirements

### Requirement: Проверка настроек начала интервала
Валидатор SHALL проверять xf.dt.bin по схеме компонента и правилам выбора таблицы прямого входа.

#### Scenario: Неверный вход
- **WHEN** table отсутствует среди известных выходов родителя или пропущено column
- **THEN** проверка указывает соответственно на properties/table или properties/column

#### Scenario: Неверная длительность
- **WHEN** count равен 0, −1, 1.5 или 100000001 либо unit равен month
- **THEN** проверка отклоняет описание с указателем на properties/count или properties/unit соответственно
