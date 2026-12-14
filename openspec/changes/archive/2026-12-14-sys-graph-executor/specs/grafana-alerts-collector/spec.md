# Spec Delta

## MODIFIED Requirements

### Requirement: Запрос типа grafana_alerts
Узел `src.grafana_alerts` SHALL выполняться в Grafana подключения из поля `connection` узла, в режиме из свойства `query`. Результат SHALL становиться типизированной таблицей узла с именем `output`.

#### Scenario: Неизвестная Grafana
- **WHEN** подключение из `connection` недоступно при исполнении
- **THEN** узел завершается ошибкой `source_failed` с именем подключения и запуск останавливается

#### Scenario: Неизвестный режим
- **WHEN** `query = "silences"`
- **THEN** описание не проходит проверку свойств узла с перечнем допустимых режимов `active`, `rules`, `history`
