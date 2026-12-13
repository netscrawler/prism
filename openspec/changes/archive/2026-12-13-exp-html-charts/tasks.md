# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: E1.1–E1.5 в архиве. Ponytail full.

## 1. Ассеты

- [x] 1.1 `assets/js/echarts.min.js` 5.6.0 с указанием версии и лицензии в `assets/README.md`, `embed`; `init.js` (D1, D3). Проверка: `go build ./...`.

## 2. Опции

- [x] 2.1 Поддержать `formats` в схеме, валидации layout и разрешённом документе (D2). Построители опций для 14 видов через реестр видов, легенда, высоты, палитра, ось X по типу, `animation:false`, форматы в поле `fmt`. Golden-тесты JSON опций на фикстуре каждого вида и тест формата `percent` из layout. В опциях нет функций и строк-функций. Проверка: `go test ./internal/export/...`.
- [x] 2.2 Вывод графиков в html и хеши скриптов (D4). Тест: хеши `echarts.min.js` и `init.js` в `ScriptHashes`; опции экранированы. Проверка: `go test ./internal/export/render/html/...`.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. Отрисовка в браузере и сравнение JS-форматтера с Go проверяются в E1.7 (нужен chromium). E02 — кроме CSP-заголовков (E5.2).
- [x] 3.2 `/security-review` (скрипты в html), замечания устранены. Ограничить глубину Treemap 256 уровнями и проверить `chart_too_large` с путём блока на 257-м уровне.

## Результаты проверки

- `CGO_ENABLED=1 go build ./...` и `CGO_ENABLED=1 go test ./...` завершились с кодом 0.
- `CGO_ENABLED=1 go tool golangci-lint run` вернул `0 issues`. В `node --test assets/js/init.test.cjs` прошли 3 теста из 3.
- Chromium 139 отрисовал 14 SVG-графиков на двух вкладках под тестовым CSP с хешами скриптов. Перехват зафиксировал 0 сетевых запросов, консоль зафиксировала 0 ошибок и предупреждений. Значение `0.25` отобразилось как `25 %`.
- Локальное ревью проверило экранирование JSON, хеши встроенных скриптов и отсутствие внешних ресурсов. Treemap из 256 уровней отрисовался в Chromium под тестовым CSP. Go-тест подтвердил `chart_too_large` с путём блока на 257-м уровне.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(export): графики на ECharts`.
