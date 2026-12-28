# Spec Delta

## ADDED Requirements

### Requirement: Преобразования строк и длина в каталоге
Реестр SHALL описывать xf.concat, xf.trim, xf.case, xf.length и xf.substring как преобразования без подключения с одним обязательным входом и одной выходной таблицей.

#### Scenario: Общие свойства
- **WHEN** редактор запрашивает каталог и схему v2
- **THEN** обязательны имена таблицы table и поля column, необязательно имя добавляемого поля output_column
- **AND** разрешены только общие свойства и настройки выбранной операции

#### Scenario: Необязательные настройки операций
- **WHEN** запрошена схема узла
- **THEN** xf.concat принимает строковый suffix, у xf.trim дополнительных настроек нет
- **AND** xf.case принимает mode из upper, lower, title, а xf.length принимает unit из characters, bytes
- **AND** xf.substring принимает целые start от 1 до 2147483647 и length от -2147483647 до 2147483647 включительно
