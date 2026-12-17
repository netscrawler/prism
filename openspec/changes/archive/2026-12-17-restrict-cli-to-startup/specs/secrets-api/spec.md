# Spec Delta

## MODIFIED Requirements

### Requirement: Запись секрета
Admin SHALL создавать секрет `{name, host, value}` и заменять `{host, value}` одной операцией с `If-Match` и увеличением revision. Имя неизменяемо. Значение — 1–65536 байт, шифруется по правилам `db-secrets`. Editor и viewer получают 403.

#### Scenario: Замена значения
- **WHEN** admin заменяет значение с актуальным `If-Match`
- **THEN** revision увеличен, следующие запуски используют новое значение
