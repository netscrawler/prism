# Proposal

## Why

Чтобы html, pdf, png и xlsx показывали одно и то же число одинаково, формат значения должен быть выразим числовым форматом Excel, а функция форматирования движка — давать ровно тот текст, который покажет Excel. В `exportV2` есть `FormatValue` с тремя форматами, не связанный с Excel. Этап EXP-1, изменение E1.3.

## What Changes

- Форматы колонки или метрики: `number`, `integer`, `percent` (0.12 → 12 %), `money`, `date`, `datetime`, `duration`, `text`; без явного формата — по типу колонки (EXP-FMT-01).
- Настройки: `decimals`, `prefix`, `suffix`, `scale`, `currency` (`RUB|USD|EUR`), `date_style` из фиксированного списка, `null_text`. Локаль ru: разделитель тысяч — неразрывный пробел, десятичный — запятая (EXP-FMT-02).
- Каждое сочетание формата и настроек однозначно переводится в числовой формат Excel, а `FormatValue` даёт тот же текст, что Excel с этим форматом; настройка, не выразимая форматом Excel, в набор не входит (EXP-FMT-03).
- Значения с часовым поясом приводятся к `report_timezone` (по умолчанию `Europe/Moscow`), значения без пояса считаются локальными (EXP-TBL-05).

Требования: EXP-FMT-01..03, EXP-TBL-05. Приёмка: E04.

## Capabilities

### New Capabilities
- `export-value-format`: форматирование значений ячеек и метрик, однозначно совпадающее с числовым форматом Excel, и часовой пояс отображения.

### Modified Capabilities

## Impact

- Код: `internal/export/format` (`FormatValue`, `ExcelNumFmt`), перенос и переделка `exportV2:internal/layout/format.go`; поля формата в моделях колонки и метрики (E1.1) и в схеме реестра.
- Проверка эквивалентности использует `github.com/xuri/excelize/v2` (уже в go.mod).
- Предпосылка: E1.1 в архиве.
