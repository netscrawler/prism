# Spec Delta

## ADDED Requirements

### Requirement: Проверка настроек округления чисел
Валидатор SHALL проверять xf.num.round по схеме компонента и правилам выбора таблицы прямого входа.

#### Scenario: Неверная точность
- **WHEN** decimals равен −19, 19, 0.5 или строке "2"
- **THEN** проверка отклоняет описание с указателем на properties/decimals

#### Scenario: Чужая таблица
- **WHEN** table отсутствует среди известных выходов родителя
- **THEN** проверка указывает на properties/table
