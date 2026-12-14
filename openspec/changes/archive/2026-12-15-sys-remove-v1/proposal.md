# Proposal

## Why

После перевода хранения, исполнения и выхода на v2 в коде остаются исполнение v1, старый экспортёр с go-template и wkhtmltopdf, шаблоны экспорта и `cmd/live-server`. Обратной совместимости нет, поэтому всё это удаляется в том же выпуске. Этап SYS-2, изменение S2.7.

## What Changes

- **BREAKING:** удаляются исполнение v1 (`internal/processor/pipeline`, `processor.Process`, `collector.Collect` по карточкам, модели `Card`, `Pipeline`, `Step`, `Export`, `Report` v1), старый экспортёр `internal/exporter/*` (wkhtmltopdf, png-таблицы, go-template), `internal/pkg/text/func_map.go` для экспорта, шаблоны экспорта и `models.ReportFormat`/`export_formats` (SYS-MIG-01, EXP-OUT-01).
- **BREAKING:** удаляется `cmd/live-server`: его роль закрывает предпросмотр узла (S5.1) (раздел 21 ТЗ экспорта).
- Удаляется зависимость `github.com/SebastiaanKlippert/go-wkhtmltopdf` и всё, что использовалось только удалённым кодом (`go mod tidy`).
- Документация (README, `docs/`) больше не описывает формат v1, шаблоны и live-server.

Поведение системы не меняется: v2 уже работает (S2.1–S2.6). Изменение — удаление кода.

Требования: SYS-MIG-01. Приёмка: отдельного сценария нет; проверка — сборка, тесты и отсутствие ссылок на удалённые пакеты.

## Capabilities

### New Capabilities

### Modified Capabilities

## Impact

- Удаляются пакеты и файлы, перечисленные выше, их тесты и моки; `Taskfile.yml` (сборка live-server), `.gitignore`-записи live-server при наличии.
- `go.mod`/`go.sum` — `go mod tidy`.
- Предпосылки: S2.1–S2.6 в архиве.
