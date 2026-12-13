# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`; для задач с браузером дополнительно `task test:chromium` (нужны chromium и Liberation Sans).
> Предусловие: E1.1–E1.6 в архиве. Ponytail full.

## 1. Браузер

- [x] 1.1 `internal/export/browser`: пул с семафором и пересозданием, настройка `export.chromium_path` и лимит параллелизма в конфиге и `config.example.yaml` (D1). Тест под тегом: убитый процесс chromium — следующий рендер успешен. Проверка: `task test:chromium`.
- [x] 1.2 Блокировка сети (D2). Тест под тегом: страница с `<img src="http://127.0.0.1:<порт>">` — тестовый сервер не получил запроса. Проверка: `task test:chromium`.

## 2. Пагинация и печать

- [x] 2.1 `paginate.js` (D3) и печать pdf, скриншоты png (D4). Тесты под тегом: длинная таблица режется с шапкой; вкладка с новой страницы; колонтитулы с подстановкой на каждой странице; длинный текст — `block_too_tall`; число png равно числу страниц pdf. Проверка: `task test:chromium`.
- [x] 2.2 Сравнение JS-форматтера графиков с `FormatValue` на наборе E04 (D6). Проверка: `task test:chromium`.

## 3. Контракт

- [x] 3.1 `export.Render` (D5): форматы html, pdf, png, ошибки по форматам, имена артефактов. Тесты: ошибка pdf не отменяет html (без браузера — подменой печати); имена с суффиксами страниц. Проверка: `go test ./internal/export/...` и `task test:chromium`.
- [x] 3.2 Задача `test:chromium` в `Taskfile.yml`, описание зависимостей (chromium, Liberation Sans) в README. Проверка: команда из README выполняется.

## 4. Интеграция

- [x] 4.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run` и `task test:chromium`, вывод приложить. E03 закрыт.
- [x] 4.2 `/security-review` (EXP-SEC-04: chromium-бэкенд), замечания устранены.

## Результаты проверки

- `CGO_ENABLED=1 go build ./...` и `CGO_ENABLED=1 go test ./...` завершились с кодом 0. `go tool golangci-lint run` вернул `0 issues`.
- `EXPORT_CHROMIUM_PATH=/usr/lib64/chromium-browser/headless_shell task test:chromium` завершился с кодом 0. Свежий прогон подтвердил E03 и E04. Тест E03 проверил три страницы PDF и PNG в масштабе 2×, повтор шапки таблицы, колонтитулы на каждой странице, новую страницу вкладки с графиком и ошибку `block_too_tall`. В E04 совпали все 157 примеров.
- `node --test assets/js/init.test.cjs` вернул `3 pass, 0 fail`. Дополнительный прогон тестов браузера и форматов прошёл на полном Chrome 139.
- Локальное ревью проверило границу между данными отчёта, HTML и Chromium. Песочница Chromium включена, рендеры используют отдельные профили, а перехват запросов вкладки включается до загрузки документа. Тест подтвердил ноль запросов за внешним изображением и успешную загрузку ресурса `data:`. При подключении `snk.report` в S2.5 исполнитель передаёт контекст запуска с дедлайном.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): pdf и png через chromium`.
