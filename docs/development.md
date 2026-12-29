# Разработка и отладка

[Документация Prism](README.md)

## Локальная разработка и отладка

На Linux нужны Bash 4.3+, curl, локальный Docker Compose v2 с `up --wait`, Go 1.27.3, GCC для CGO, Node.js 24.7+ с npm и Task v3. Без отдельного Task используйте `go tool task dev`. Первый запуск загружает зависимости и образы, рабочие токены не нужны.

```bash
task dev
```

Откройте [вход в Prism](http://127.0.0.1:5173/login) после запуска API и Vite. Для администрирования войдите как `admin`. Начальный пароль показывает команда ниже. При первом входе задайте новый пароль, он сохранится в dev-базе.

```bash
grep '^PRISM_BOOTSTRAP_ADMIN_PASSWORD=' .prism-dev/.env
```

| Команда | Что происходит |
| --- | --- |
| `task dev:up` | Поднимает только PostgreSQL 9.6 и заглушки, создаёт локальные настройки. Администратор создаётся при первом запуске Go. |
| `task dev` | Выполняет подготовку, запускает Go с debug-логами и Vite с HMR на хосте. После изменений Go перезапустите команду. |
| `task dev:debug` | Запускает тот же контур под Delve без оптимизаций Go. |
| `task dev:down` | Останавливает контейнеры, сохраняет том базы. Сначала остановите Go и Vite через Ctrl+C. |
| `task dev:reset` | **Удаляет все данные dev-базы этой копии проекта**, пересоздаёт схему и примеры. Сначала остановите Go и Vite. |

Используйте именно `127.0.0.1:5173`, этот адрес разрешён для входа. Vite проксирует `/api` в Go на порту 8080. [Готовность](http://127.0.0.1:9090/readyz) и метрики доступны на 9090, база `prism_dev` на 15432 (пользователь `prism`). На 18081 заглушка отвечает на Telegram getMe/getUpdates и отдаёт данные отчётов.

### Что посмотреть на стенде

Войдите как **`demo`** с паролем из `.prism-dev/demo-password` (`cat .prism-dev/demo-password`). Это локальный редактор, от имени которого Prism выполняет примеры. В журнале откройте успешный запуск и скачайте результат. Файлы доступны только автору. Для PDF и PNG установите Chromium в PATH или задайте `export.chromium_path` в `dev/config.yaml`.

| Отчёт | Где смотреть |
| --- | --- |
| Orders | Дашборд заказов за неделю с показателями, динамикой оплат и отгрузок |
| Traffic | Дашборд маркетинга с долями визитов и заявками по каналам |
| Sales, Tickets | Таблицы продаж и обращений в HTML, выгрузка в CSV |
| Stock | Остатки и резерв на складах, XLSX и CSV |
| Budget | Сравнение плана и факта расходов в PDF |
| Funnel | Воронка от визита до оплаты в PNG |
| Shift | Текстовая сводка дежурного |

В справочниках есть группы доступа, чаты, получатели, локальное HTTP-подключение DemoHTTP, выключенные расписания, отключённое правило оповещения и Lua-скрипт. Импортированный `AvailableStock.lua` закрыт до [явного назначения владельца](operations.md#переход-на-права-lua) по UUID `00000000-0000-4000-8004-000000000001`. Демоотчёты не связаны с доставкой. `task dev:up` добавляет недостающие записи в базу. После готовности API `task dev` и `task dev:debug` выполняют исходные примеры без успешного запуска `demo` нужного типа или незавершённых заданий. Автопубликация дашборда пропускается, если для него включены оповещения. Локальные правки сохраняются. Если срок хранения файлов истёк, запустите отчёт ещё раз вручную.

Конфигурация находится в [dev/config.yaml](../dev/config.yaml). Команды очищают унаследованные `PRISM_*` и запускают Go из `.prism-dev/`. Каталог содержит секреты, бинарники и артефакты, исключён из Git и сохраняется при сбросе. Не удаляйте ключ и пароль БД, пока используете том. Имя проекта Compose зависит от абсолютного пути репозитория. Миграции автоматически применяются только на пустом томе. На старом томе до запуска примените недостающие SQL по порядку (включая `028_group_description.sql` и последующие) или пересоздайте базу через `task dev:reset`. Для проверки жизненного цикла остановите стенд и запустите `bash dev/test.sh` (временная копия, те же порты).

### GoLand и VS Code

Откройте корень проекта. Для обычного запуска выберите **Prism dev** (GoLand с Shell Script или VS Code со встроенным JavaScript Debugger). Для отладки вместо обычного запуска выполните в терминале следующие команды.

```bash
go install github.com/go-delve/delve/cmd/dlv@v1.27.2
export PATH="$(go env GOPATH)/bin:$PATH"
task dev:debug
```

Выберите **Prism Delve** в режиме Debug (в VS Code требуется расширение Go). Отладчик подключится к `127.0.0.1:2345`. Поставьте точку останова в `AuthHandler.Login` и нажмите кнопку входа в браузере. Останавливайте стенд в терминале, отключение IDE оставляет Delve запущенным.

## Веб-кабинет

Для разработки и ревью экранов используйте [визуальный стандарт](ui/style.md) и [интерактивный образец](ui/reference.html). Образец открывается локально в браузере без сборки и сервера.

При `web.enabled: true` оболочка открывается по `/` на том же адресе, что и API. Для входа откройте `/login`, для управления сеансами — `/profile`.

Для `task build`, `task run` и сборки образов используется Node.js 24 LTS. Vite очищает и собирает `internal/web/dist/site`, после чего проверяются входной HTML и файлы манифеста. Для снимков дашбордов Vite отдельно собирает автономные ресурсы в `internal/export/snapshot/dist/build`. Go включает обе сборки в `bin/prism`. При ручном запуске перед компиляцией Go выполните `npm --prefix frontend run build:snapshot` после установки зависимостей. При изменении компонентов снимка повторите сборку и перезапустите сервер. Команды `task dev` и `task dev:debug` собирают снимки автоматически. Установленному бинарнику достаточно файлов конфигурации и серверных зависимостей приложения. Браузер загружает его ресурсы с того же адреса. Обычные `go build ./...` и `go test ./...` работают из чистой копии до сборки фронтенда.

Для разработки запустите `prism` с тестовой конфигурацией. В другом терминале выполните команды ниже. Vite проксирует `/api` на локальный сервер. Если порт отличается, задайте `PRISM_DEV_URL`. Для разработки входа разрешите адрес Vite в `web.public_origin` тестовой конфигурации, сохранив ограничения сессий на рабочем сервере.

```bash
npm --prefix frontend ci
PRISM_DEV_URL=http://127.0.0.1:8080 npm --prefix frontend run dev
```

Для проверки релизной сборки запустите команды на тестовом стенде.

```bash
task build
./bin/prism version
./bin/prism run -config /путь/к/конфигурации.yaml
```

В другом терминале установите Chromium для Playwright командой `cd frontend && npm exec -- playwright install chromium` или задайте `PRISM_CHROMIUM_PATH` для установленного Chromium. Из корня репозитория запустите `PRISM_E2E_URL=http://127.0.0.1:8080 npm --prefix frontend run e2e -- --grep @F01`. Тесты обращаются к запущенному бинарнику.

### Как добавить компонент отчёта

1. Опишите входы, подключение, свойства и выходы узла в [реестре](../internal/component/registry.go). Добавьте исполнение в соответствующую ветку пайплайна. Проверьте валидный документ, недопустимые связи и ошибки свойств на сервере.
2. С ролью редактора сверьте `GET /api/v1/components`, `/api/v1/schema/report` и `/api/v1/dictionaries`. В [редакторе](../frontend/src/pages/report-editor/model/components.ts) разрешайте новый тип после проверки, что форма умеет читать и сохранять все поля без потерь. Обновите [фикстуры](../frontend/e2e/contracts.ts) и проверьте переходы форма → JSON → форма, предпросмотр и сохранение на стенде.
3. При изменении OpenAPI обновите матрицу и выполните `npm --prefix frontend run generate`. Проверьте `CGO_ENABLED=1 go test ./internal/component ./internal/dsl ./internal/pipeline/... ./internal/api/http/...`, `npm --prefix frontend run check`, `npm --prefix frontend test` и [браузерную приёмку](ui/acceptance.md).

## Структура проекта

```text
cmd/prism/               запуск prism и управление настройками приложения
internal/app/            сборка зависимостей, первый запуск и восстановление
internal/api/http/       веб-API и проверка доступа к маршрутам
internal/service/        операции с отчётами, скриптами и секретами
internal/collector/      сборщики (Metabase, Jira, AppMetrica, Zabbix)
internal/pipeline/       исполнение графа DSL v2
internal/processor/      исполнение Lua и работа с DuckDB
internal/export/         формирование артефактов из layout
internal/delivery/       доставка (Telegram, Max, SMTP, SMB)
internal/sheduler/       планировщик
internal/runqueue/       очередь запусков и воркеры
internal/orchestrator/   подготовка запуска, публикация и доставка результатов
internal/generator/      запуск графа отчёта и сбор файлов
internal/tg_bot/         логика Telegram-бота
migrations/              миграции БД
```

## Разработка

```bash
CGO_ENABLED=1 go build ./...
go test ./...
go tool golangci-lint run
```

Для фронтенда выполните из корня репозитория:

```bash
npm --prefix frontend ci
npm --prefix frontend run check      # клиент OpenAPI, TypeScript, ESLint с правилами FSD и Prettier
npm --prefix frontend run lint:fix   # автоисправления ESLint и форматирование Prettier
```

Для отдельных проверок без записи используйте `npm --prefix frontend run lint` и `npm --prefix frontend run format:check`. Чтобы только отформатировать файлы, выполните `npm --prefix frontend run format`.

Для браузерных тестов экспорта нужны Chromium или Chromium Headless Shell, шрифт Liberation Sans и утилиты Poppler `pdftoppm` и `pdftotext`. Сравнение форматов проверено на Fedora 44 с Chromium Headless Shell 153.0.8010.36, Liberation Sans 2.1.5 и Poppler 26.01.0.

Запускайте тесты от обычного пользователя с включённой песочницей Chromium. Команда найдёт браузер в `PATH`.

```bash
task test:chromium
```

На Fedora для Chromium Headless Shell можно задать путь явно.

```bash
PRISM_EXPORT_CHROMIUM_PATH=/usr/lib64/chromium-browser/headless_shell task test:chromium
```

Чтобы сохранить изображения различий при сбое проверки единого вида, запустите тесты с флагом `-artifacts`. Путь к изображению появится в выводе теста.

```bash
go test -tags chromium ./internal/export -run 'TestKitchen' -artifacts -outputdir "$(mktemp -d)"
```
