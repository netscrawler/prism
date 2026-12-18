# Prism — правила работы агентов

Общаемся по-русски.

## О проекте
Prism — платформа автоматизации отчётности и визуализации данных. Основные функции — сбор данных из источников (Metabase, Jira, AppMetrica, Zabbix), обработка пайплайном (Lua-скрипты, SQL над DuckDB), экспорт в text/html/png/pdf/csv/xlsx и доставка (Telegram, Max, SMTP, SMB). Отчёты, cron-расписание и логи — в PostgreSQL. Подробный обзор — `README.md`.

- `cmd/prism` — основной бинарник `prism`.
- `internal/`: `collector` (сбор), `processor` (обработка; `processor/lua` — Lua-песочница, граница безопасности), `generator` (генерация отчётов), `delivery` (доставка), `sheduler` (планировщик — именно `sheduler`, с опечаткой), `orchestrator`, `tg_bot` (Telegram-бот), `cli` (команды CLI), `api`/`web`/`auth`/`store` (веб-ЛК и HTTP API), `db` (sqlc).
- `docs/api/` — требования и OpenAPI веб-ЛК; `swagger.yaml` — публичный HTTP API отчётов.
- `CLAUDE.md` в корне — те же правила для другого агента; правки правил вносить синхронно в оба файла.

## Модели
- Основная сессия (Opus) ведёт требования и grilling, проверяет артефакты OpenSpec, диагностирует баги и проводит ревью. Спорные решения — через `advisor`.
- Поиск и чтение кода — субагент `Explore` с `model: haiku` (внутри — `codegraph explore`).
- Написание кода по задачам из `tasks.md` — субагент `general-purpose` с `model: sonnet`.
- Промпт субагенту самодостаточен — он не видит разговора: задача из `tasks.md`, пути к файлам, критерий готовности, «ponytail full», «не править сгенерированный код».
- После каждой задачи Opus смотрит диф и запускает проверку (см. «Проект»). Галочка в `tasks.md` — только после этого.
- Задачи выполняются по очереди; параллельно — только если явно не трогают общие файлы.
- Эскалация: если Sonnet дважды не справился с задачей (build/тесты/линт красные), Opus делает её сам, при сомнениях — `advisor`.

## Процесс: openspec
- Любое изменение кода или поведения — через openspec: `/opsx:propose` → `/opsx:apply` → `/opsx:archive`.
- `/opsx:propose` (`openspec-propose`) всегда выполняет субагент `gpt-6.3-astra` с уровнем рассуждения `high`. Основная сессия проверяет артефакты перед `/opsx:apply`.
- Без openspec можно: опечатки, комментарии, форматирование, бамп зависимостей.
- Перед `/opsx:propose`, если требования не заданы явно, — скилл `grilling`. При любой неясности по ходу работы — тоже grilling, не угадывать.
- Договорённости из grilling записываются в `design.md` изменения, а не остаются в чате.
- Баг: сначала первопричина через `diagnosing-bugs` (Opus), потом фикс.
- Коммит — после каждого `/opsx:archive`, в стиле репо: `feat(scope): описание` на русском. Push и деплой — только по команде.
- В сообщениях коммитов и описаниях PR никогда не упоминать Anthropic и Codex: без `Co-Authored-By`, без «Generated with Codex», без слова Codex в заголовке и теле (AGENTS.md называть «правила агента»).

## Качество
- Всегда `ponytail` (full): минимальное полное изменение. Требование передаётся и субагентам.
- Для любой работы с UI, включая мелкие правки и ревью, обязательны оба навыка — `frontend-design:frontend-design` (визуальный дизайн и доступность) и `mattpocock-skills:codebase-design` (структура и тестируемость модулей). Явно указывать оба навыка в каждом задании субагенту по UI.
- Перед проектированием, реализацией и ревью UI прочитать [визуальный стандарт](docs/ui/style.md) и открыть [утверждённый образец](docs/ui/reference.html). Передавать оба пути в каждом задании субагенту по UI. Изменённые экраны сверять с образцом в обеих темах по U39.
- Новая логика — с тестом, написанным до кода или вместе с ним (моки mockery, `pgxmock`).
- «Готово» / «тесты проходят» — только с выводом команды (`verification-before-completion`).
- После каждого завершённого изменения запускать независимого субагента `gpt-6.3-astra` с уровнем рассуждения `high`. Субагент сверяет диф с актуальной документацией, включая применимые требования, план, OpenSpec и критерии приёмки, и указывает расхождения со ссылками на файлы. Устранить замечания и повторить ревью перед архивацией или сдачей изменения.
- После реализации каждого изменения OpenSpec и перед архивацией или сдачей обязательны `code-simplifier` на изменённых файлах и `ponytail-review`. Устранить замечания и повторить проверки проекта после правок.
- Изменения в `internal/processor/lua/` (Lua-песочница — граница безопасности) — `/security-review` перед archive.

## Проект
- Проверка: `go build ./... && go test ./... && go tool golangci-lint run` (линтер — go tool в go.mod, глобальный бинарник может быть собран старым Go).
- Нужен CGO (DuckDB): `CGO_ENABLED=1` и GCC. `task build` собирает статический linux/amd64 с GCC и библиотеками glibc.
- Бинарник `prism` собирается из `cmd/prism`. Запуск: `task run` — читает `config/local.yaml` (в .gitignore; образец `config/config.example.yaml`, `config/example.env`).
- Генерируемый код не править: `internal/db/sqlcgen/` — менять `internal/db/queries/*.sql`, затем `task generate` (sqlc); `*/mock/mocks.go` — менять интерфейс, затем `go tool mockery`.
- Миграции `migrations/init.sql/` применяются только при первом старте пустой БД (`docker-entrypoint-initdb.d`). Старые файлы не править; схему менять новым `NNN_*.sql`, добавить его в `schema` в `sqlc.yaml` и отметить в `tasks.md`, что на существующей БД его надо накатить вручную.
- Без явной просьбы не трогать `deploy/ansible` и `.github/workflows`.

## Agent skills

### Issue tracker

Issues — локальные markdown-файлы в `.scratch/<feature>/`. См. `docs/agents/issue-tracker.md`.

### Triage labels

Стандартные: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. См. `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` и `docs/adr/` в корне. См. `docs/agents/domain.md`.
