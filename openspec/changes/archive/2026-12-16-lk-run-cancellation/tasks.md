# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: L7.1–L7.5 в архиве. Ponytail full.

## 1. Движки

- [x] 1.1 Тесты прерывания на текущих библиотеках: бесконечный Lua с `SetContext`, долгий запрос DuckDB с `QueryContext`. Результат записать сюда; если не прерывается — дополнить задачи по D3. Проверка: `go test ./internal/processor/lua/... ./internal/processor/duck/...`.
- [x] 1.2 Контекст запуска во всех VM Lua и запросах DuckDB, освобождение соединения и временных файлов (D1, D2). Проверка: тесты 1.1 зелёные.

Результат 1.1: gopher-lua 1.1.2 прервал активный `while true do end` через `SetContext`; duckdb-go 2.20000.0 прервал активный агрегат через `QueryContext` с `ErrorTypeInterrupt`, соединение выполнило следующий запрос. Оба теста подтвердили возврат менее чем за секунду в десяти прогонах. Изоляция исполнения по D3 не требуется.

Результат 1.2: прерывание активного CTAS проходит через штатный `Session.MaterializeWithViews`. Синхронный откат освобождает транзакцию до возврата, затем то же соединение может повторно использовать имена таблицы и представления. После отмены Lua граф удаляет рабочий каталог. Отмена проверяется до однооператорного `Prepare`; драйвер не предоставляет прерывание внутри этого вызова.

## 2. Слот

- [x] 2.1 Освобождение слота после фактической остановки (D4). Тесты A32: 100 прерванных запусков — число горутин и открытых файлов возвращается к исходному (`runtime.NumGoroutine`, `/proc/self/fd`); зависший HTTP-источник и рендер прерываются. Проверка: `go test ./internal/runqueue/...`.

Проверка 2.1: PostgreSQL 18.6 — `TestPostgresInterruptedLuaRunsReleaseWorkerSlot` PASS (5,66 с), включая отказ выдать слот во время очистки. `TestRunCancellationClosesHTTPSourceRequest` PASS (0,08 с). Chromium 139 — `TestRunHTMLCancelsBlockedChromium` PASS (9,65 с), включая следующий рендер в том же пуле.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A32 закрыт.
- [x] 3.2 `/security-review` (Lua-песочница), замечания устранены.

Ревью безопасности выполнено локально по диффу и штатному пути `pipeline → RunTables`. Изменения в пакете Lua касаются только теста. Проверены передача контекста в VM до вызова скрипта, закрытие VM, ограничения глобальных функций и модулей, доступ к параметрам и подавление прямого логирования. Все 7 тестов `Test(Sandbox|RunTables|LuaSetContext)` прошли. Замечаний по изменению границы доступа нет.

Проверка после ревью (CGO, PostgreSQL 18.6, `-p 2`, тесты без кеша):

```text
go build: PASS
ok  support_bot/internal/pipeline       1.896s
ok  support_bot/internal/processor/duck 0.270s
ok  support_bot/internal/processor/lua  0.027s
ok  support_bot/internal/runqueue       9.054s
go test: PASS
0 issues.
golangci-lint: PASS
```

Усиленные проверки после `code-simplifier`: три прогона очереди с возвратом числа горутин и дескрипторов к базовому уровню, два прогона Chromium с проверкой закрытия отменённой вкладки, линт затронутых пакетов с `-tags chromium` — `0 issues`.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(runs): реальное прерывание запусков`.
