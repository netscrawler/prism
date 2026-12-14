# Spec Delta

## MODIFIED Requirements

### Requirement: Запрос типа zabbix
Узел `src.zabbix` SHALL выполняться в Zabbix подключения из поля `connection` узла. Свойство `query` SHALL содержать JSON-объект с ключами `method` и `params`, которые передаются в JSON-RPC вызов Zabbix. Результат SHALL становиться типизированной таблицей узла с именем `output`.

#### Scenario: Неизвестный Zabbix
- **WHEN** подключение из `connection` недоступно при исполнении
- **THEN** узел завершается ошибкой `source_failed` с именем подключения и запуск останавливается

#### Scenario: Некорректный query
- **WHEN** `query` не является JSON-объектом или содержит ключ, отличный от `method` и `params`
- **THEN** описание не проходит проверку свойств узла, запрос в Zabbix не отправляется
