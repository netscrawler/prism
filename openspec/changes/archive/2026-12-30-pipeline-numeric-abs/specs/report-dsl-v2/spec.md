# Spec Delta

## ADDED Requirements

### Requirement: Проверка настроек модуля числа
Валидатор SHALL проверять xf.num.abs по схеме компонента и правилам выбора таблицы прямого входа.

#### Scenario: Чужая таблица
- **WHEN** table отсутствует среди известных выходов родителя
- **THEN** проверка указывает на properties/table

#### Scenario: Пустое имя поля
- **WHEN** column задан пустой строкой
- **THEN** проверка указывает на properties/column
