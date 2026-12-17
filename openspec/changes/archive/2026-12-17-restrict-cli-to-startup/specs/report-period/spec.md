# Spec Delta

## MODIFIED Requirements

### Requirement: Период по умолчанию
У отчёта SHALL быть поле `default_period` (один из четырёх периодов, по умолчанию `today`), которое задаётся в DSL и читается редактором в составе DSL. Запуски по cron и кнопкой «▶️ Запустить» SHALL использовать его. Неизвестное значение MUST отклоняться при проверке и записи в ЛК.

#### Scenario: Ежедневный отчёт за вчера
- **WHEN** у отчёта `default_period = "yesterday"` и cron в 09:00
- **THEN** запрос получает `period_from` — начало вчерашнего дня

#### Scenario: Опечатка
- **WHEN** в ЛК сохраняют отчёт с `default_period = "weak"`
- **THEN** загрузка отклоняется с ошибкой про `default_period`
