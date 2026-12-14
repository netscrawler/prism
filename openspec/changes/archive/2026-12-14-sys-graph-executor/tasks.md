# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: S2.1, S2.2 в архиве. Ponytail full. Сгенерированный код не править: моки — `go tool mockery`.

## 1. DuckDB

- [x] 1.1 `duck.Session` (D2): один DuckDB на запуск в рабочем каталоге, лимиты из конфига (`duckdb.*`, `run.workdir` в `config.example.yaml`), ленивая регистрация, материализация `xf.sql`, типы по EXP-TBL-02. Тесты: DECIMAL → number, INTERVAL → duration, LIST → string JSON, BLOB — ошибка; источник регистрируется один раз на цепочку SQL → SQL. Проверка: `go test ./internal/processor/duck/...`.

## 2. Источники

- [x] 2.1 `table.FromMaps` с порядком первого появления и явным нативным порядком. Тест: поля JSON `b, a` → колонки `b, a`. Проверка: `go test ./internal/export/table/...`.
- [x] 2.2 Перевести коллекторы `postgres`, `prometheus`, `grafana`, `zabbix` на `SourceRequest` и таблицы (D3). Тесты каждого коллектора по сценариям MODIFIED-требований. Проверка: `go test ./internal/collector/...`.
- [x] 2.3 Перевести `httpcoll`, `metabase`, `jira`, `appmetrica`; `src.http` по подключению или полному URL, секрет узла. Тесты по сценариям `http-collector`. Проверка: `go test ./internal/collector/...`.

## 3. Исполнитель

- [x] 3.1 `internal/pipeline.Run` (D1): нужные узлы и `pruned`, параллельные источники с лимитом, порядок `nodes` для остальных, `source_failed` с остановкой (D4), исполнители `src.*` и `xf.sql` в реестре. Тесты на детерминированных имитаторах источников: висячий источник — `pruned`; два источника параллельно; ошибка источника отменяет остальные; правка подключения после старта не влияет (снимок в памяти); SQL-узлы двух независимых веток получают свои входы с одинаковым `output` через временные представления. Проверка: `go test ./internal/pipeline/...`.

## 4. Интеграция

- [x] 4.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. S06 закрыт.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(pipeline): исполнение графа на одном DuckDB`.
