# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Ponytail full. Требования — `docs/export/requirements.md`. Код из ветки `exportV2` переносить выборочно (`git show exportV2:<путь>`), без legacy-путей.

## 1. Таблица

- [x] 1.1 `internal/export/table` (D1): типы, таблица, `ToCEL`. Табличные тесты на каждый тип, включая `duration` и `datetime` с поясом. Проверка: `go test ./internal/export/table/...`.

## 2. Layout и реестр

- [x] 2.1 Модели layout, страницы, вкладок, строк и шести блоков, `on_click`, `CleanFileName` (D5). Тесты: `CleanFileName` на путях, CR/LF и пустом значении. Проверка: `go test ./internal/export/layout/...`.
- [x] 2.2 Реестр блоков и 14 видов графиков с полями EXP-CHT-01 и матрицей форматов EXP-OUT-02, палитра (D2, D4). Тесты: все 14 видов зарегистрированы; контраст пресетов. Проверка: `go test ./internal/export/layout/...`.
- [x] 2.3 Генерация JSON Schema 2020-12 из реестра и проверка описания схемой (D3), `go get github.com/santhosh-tekuri/jsonschema/v6`. Тесты на наборе примеров `internal/export/layout/testdata/{valid,invalid}`: неизвестный блок, вид, поле; `w` 0 и 13; сумма > 12; `tabs` и `rows` вместе; дубль формата; цвет не из палитры; `url` с `javascript:`. Проверка: `go test ./internal/export/layout/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. E01 — в части схемы; остаток — E1.2.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): модель layout и реестр блоков`.
