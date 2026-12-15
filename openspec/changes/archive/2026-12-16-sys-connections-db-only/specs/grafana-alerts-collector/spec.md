# Spec Delta

## ADDED Requirements

### Requirement: Настройки подключения Grafana
Узел `src.grafana_alerts` SHALL читать настройки источника из подключения вида `grafana` в PostgreSQL.

#### Scenario: Сохранённое подключение
- **WHEN** узел указывает имя сохранённого подключения Grafana
- **THEN** запрос использует адрес и авторизацию этого подключения
