# Proposal

## Why

Pdf и png должны выглядеть как html-дашборд. Сейчас pdf собирает wkhtmltopdf из go-template, а png рисует таблицы отдельным кодом, поэтому вид расходится. Если печатать pdf и снимать png в том же chromium из того же html, а пагинацию делать один раз по измеренным высотам, расхождений не будет. Этап EXP-1, изменение E1.7.

## What Changes

- Один экземпляр chromium на процесс, отдельная вкладка на рендер; параллельно не больше рендеров, чем генераций (LK-JOB-07); без пакетного изменяемого состояния (EXP-ENG-03).
- Chromium без сети: все ресурсы встроены, внешние запросы блокируются; рендер ограничен временем запуска через контекст (EXP-SEC-03).
- Пагинация один раз в chromium по измеренным высотам блоков: явные контейнеры страниц A4 с колонтитулами, разрыв между строками, вкладка с новой страницы, длинная таблица режется по строкам с повтором шапки (EXP-OUT-01, EXP-OUT-02).
- Pdf печатает по контейнеру на страницу; png — скриншот каждого контейнера в той же сессии с масштабом 2× (EXP-OUT-01).
- Строка или блок выше страницы: таблица режется, а график, метрика или текст выше страницы — ошибка `block_too_tall` (EXP-OUT-03).
- Контракт движка `Render(ctx, tables, layout, formats, page_context) → (artifacts, error)`: чистая функция без хранилища и БД; артефакт `{format, name, content_type, bytes}`, png — по артефакту на страницу с номером в имени (EXP-ENG-01, EXP-ENG-02, EXP-NODE-03). В этом изменении — форматы `html`, `pdf`, `png`; `xlsx`, `csv`, `text` добавят E2.1–E2.3.
- Ошибка одного формата не мешает остальным форматам узла (EXP-ERR-01).

Требования: EXP-OUT-01, EXP-OUT-03, EXP-SEC-03..04, EXP-ENG-01..03. Приёмка: E03.

## Capabilities

### New Capabilities
- `export-paged-output`: печать pdf и png из html в chromium с единой пагинацией и контракт функции рендера движка.

### Modified Capabilities

## Impact

- Зависимости: `github.com/chromedp/chromedp`, `github.com/chromedp/cdproto` (как в `exportV2`).
- Код: `internal/export/browser` (перенос `exportV2:internal/exporter/browser` с пулом вкладок и блокировкой сети), `assets/js/paginate.js`, `internal/export/render.go` (`Render`).
- Тесты с браузером — под тегом сборки `chromium` и задачей `task test:chromium`; в контейнере нужны chromium и шрифт Liberation Sans.
- Старый pdf/png-экспорт не трогается до S2.7.
- Предпосылки: E1.1–E1.6 в архиве.
