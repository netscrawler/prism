# Support TgBot

<!-- TOC -->
* [Support TgBot](#support-tgbot)
  * [Что умеет сервис](#что-умеет-сервис)
  * [Основной пайплайн](#основной-пайплайн)
  * [Требования](#требования)
  * [CLI и Конфигурация](#cli-и-конфигурация)
    * [Конфигурация](#конфигурация)
    * [Запуск приложения](#запуск-приложения)
  * [Управление данными (CTL)](#управление-данными-ctl)
  * [Telegram-бот](#telegram-бот)
  * [Деплой](#деплой)
  * [Отчёты и обработка](#отчёты-и-обработка)
  * [Структура проекта](#структура-проекта)
  * [Разработка](#разработка)
  * [Примечания](#примечания)
<!-- TOC -->

Support TgBot — сервис для автоматической генерации отчетов по данным из различных источников (Metabase, Jira, AppMetrica) и доставки результатов в Telegram, Max Messenger, email и SMB-шару.

Приложение предоставляет мощный CLI интерфейс для управления конфигурацией, отчетами и скриптами обработки данных.

## Что умеет сервис

- **Сбор данных**: Поддержка Metabase (по UUID карточек), Jira и AppMetrica.
- **Обработка данных**:
    - Использование CEL-выражений для условий отправки.
    - **Pipeline процессоры**: обработка данных с помощью **Lua-скриптов** или **SQL-запросов (DuckDB)**.
- **Планировщик**: Запуск задач по расписанию (cron) из PostgreSQL.
- **Форматы отчетов**: `text`, `html`, `png`, `pdf`, `csv`, `xlsx`.
- **Доставка**: Telegram, Max Messenger, SMTP (email) и SMB-шары.
- **Управление**:
    - Административное и пользовательское меню в Telegram.
    - CLI для экспорта/импорта отчетов и управления Lua-плагинами.
- **Надежность**: Сохранение состояния отправленных сообщений и возможность их удаления.

## Основной пайплайн

1. **Scheduler** читает активные записи из таблицы `crons`.
2. По cron-событию **EventCreator** находит связанные отчеты.
3. **Orchestrator** загружает отчёт и получателей.
4. **Generator** выполняет граф DSL v2. Узлы источников загружают данные, узлы Lua и SQL обрабатывают их, а `snk.report` формирует артефакты. Условие `evaluation` определяет, можно ли отправить результат через **delivery.Dispatcher**.
5. Результаты отправки сохраняются в БД.

## Требования

- Go `1.27.3`.
- PostgreSQL (используется для хранения настроек, отчетов и логов).
- Telegram bot token от `@BotFather`.
- Доступы к источникам данных (Metabase, Jira, AppMetrica).
- Chromium для PDF, PNG и графиков в XLSX. По умолчанию браузер ищется в `PATH`. Путь можно задать в `export.chromium_path`.
- Docker и Docker Compose (опционально).

## CLI и Конфигурация

Основной бинарник — `sbot` (собирается из `cmd/bot`).

### Конфигурация

Порядок загрузки конфига:
1. флаг `--config` (для команды `run`);
2. переменная окружения `CONFIG_PATH`;
3. файл `./config.yaml`;
4. переменные окружения и `.env`.

**Управление конфигурацией через CLI:**
```bash
# Проверить существующий конфиг
./sbot config validate -config config.yaml

# Создать пример конфигурации (YAML или ENV)
./sbot config create -format yaml -out config.yaml
./sbot config create -format env -out .env

# Обновить/нормализовать структуру конфига
./sbot config update -config config.yaml
```

### Запуск приложения

```bash
# Основной запуск
./sbot run -config config.yaml

# Упрощенный запуск (совместимость)
./sbot -config config.yaml
```

## Управление данными (CTL)

Команда `ctl` позволяет управлять отчётами, скриптами и подключениями в базе данных.

```bash
# Экспорт отчётов из БД в JSON-файлы
./sbot ctl export -config config.yaml -out ./exported_reports

# Проверка JSON-файлов отчетов перед загрузкой
./sbot ctl validate -report "reports/*.json"

# Создание отчётов из файлов
./sbot ctl apply -config config.yaml -report "reports/*.json"

# Работа с Lua-скриптами (плагинами)
./sbot ctl script create -out plugin.lua
./sbot ctl script save -config config.yaml -script plugin.lua
```

`ctl apply` создаёт отчёты выключенными и с закрытым доступом. Включить отчёт можно в ЛК. Если имя уже занято, в том числе архивным или удалённым отчётом, команда вернёт ошибку. Встроенный чат, получатель или крон с существующим ключом используется только при совпадении настроек.

Каждый файл обрабатывается в отдельной транзакции. При ошибке команда продолжает обработку остальных файлов и возвращает ненулевой код завершения. `ctl export` сохраняет текущий DSL v2 со встроенными зависимостями без значений секретов, настроек доступа и истории версий.

### Подключения к источникам

Сервис, ЛК и команды проверки отчётов читают подключения к источникам из таблицы `connections` в PostgreSQL. При чистой установке администратор создаёт записи в ЛК. Задайте `SECRETS_KEY` для хранения секретных полей. Порядок переноса файловых настроек перед обновлением описан в [руководстве по переходу на v2](docs/system/v2-release.md#обновление-установки-с-файловыми-подключениями).

Укажите имя записи в поле `connection` узла отчёта. Для `src.metabase`, `src.jira` и `src.appmetrica` имя по умолчанию — `default`.

- **PostgreSQL (`src.postgres`).** Укажите `dsn`, `statement_timeout` и `max_conns`. Поле `read_only` по умолчанию включено. В DSN используйте отдельную учётную запись с минимальными правами на чтение. Функции вроде `dblink` могут выполнять запросы вне read-only транзакции коллектора.
- **Prometheus (`src.prometheus`).** Укажите прямой `url` с необязательным `bearer_token` либо `basic_auth`. Для доступа через прокси источника данных Grafana укажите имя подключения в `grafana` и UID в `datasource_uid`. Макросы Grafana вроде `$__rate_interval` и `${__range}` не поддерживаются. Передавайте значения в `params` и подставляйте через `${name}`.
- **Grafana (`src.grafana_alerts`).** Укажите `url`, `token` и при необходимости `timeout`. Используйте токен сервисной учётной записи с минимальными правами на чтение правил и аннотаций (роль Viewer). В `query` укажите `active`, `rules` или `history`. Для `active` и `rules` доступны фильтры `folder`, `group`, `state` и `alertname`. Передавайте `state` в точности как в Grafana, например `firing` для правил или `Alerting (NoData)` для экземпляров. Для `history` доступны `from` и `to` (RFC3339 или миллисекунды Unix), `limit` (по умолчанию 10000) и `alertname`.
- **Zabbix (`src.zabbix`).** Укажите `url` веб-интерфейса, `token` и при необходимости `timeout` (по умолчанию 30s). Коллектор добавляет `/api_jsonrpc.php` и допускает только методы `*.get`. Токену выделите отдельную учётную запись с API-доступом к `*.get` и правами чтения нужных групп хостов. В `properties.query` задайте JSON, например `{"method":"problem.get","params":{"groupids":["${group}"],"severities":[4,5],"selectHosts":["host"],"selectTags":"extend"}}`. Подстановка `${name}` работает внутри строковых значений JSON, включая числовые параметры в форме `"limit": "${n}"`. Для `history.get` задавайте период и лимит, поскольку ответ может быть большим. Каждый элемент `result` становится строкой, вложенные значения — колонками вроде `hosts.0.host`. `countOutput` даёт одну строку вида `{"result":"42"}`. Значения сохраняются в представлении Zabbix, например `severity` кодом 0–5, `clock` в секундах Unix.
- **HTTP (`src.http`).** Для именованного подключения задайте `base_url` и путь в `properties.query`. Для прямого запроса используйте абсолютный HTTP(S)-URL в `properties.card_uuid`. `properties.params` добавляет параметры URL. Формат ответа определяется по Content-Type или `properties.options.format` (JSON, NDJSON, CSV, XML, XLSX, YAML, text). Среди опций доступны `headers`, `format`, `root`, `delimiter`, `sheet`, `auth`, `auth_header` и `timeout`. `root` задаёт путь через точку, например `rss.channel.item`. Учётные данные храните в секретных полях подключения. Для токена в нестандартном заголовке используйте `auth: header`, `auth_header` и `token`. Для прямых запросов сохраните секрет командой `ctl secret set -name <имя> -host <хост[:порт]>` и укажите имя в `properties.secret`. URL, параметры и дополнительные заголовки хранятся открытым текстом. Узел с прямым URL имеет доступ к сети сервиса, включая внутренние адреса. Правку таких отчётов поручайте доверенным учётным записям.

### Первый администратор ЛК

Пароль читается из stdin (в терминале — интерактивно, с повтором, без эха); длина 12–128 символов. При первом входе
пароль нужно сменить.

```bash
echo -n 'длинный-пароль-12+' | ./sbot ctl user create --login admin --role admin -config config.yaml
./sbot ctl user create --login ivanov --role editor --name "Иван Иванов" --email i@example.com -config config.yaml
```

## Telegram-бот

Включите личный кабинет (`web.enabled: true`), войдите в учётку и получите одноразовый код в профиле.
Отправьте `/link <код>` в личном чате с ботом в течение 10 минут. Отвязать Telegram можно в ЛК.

- `/start` — открыть список доступных отчётов в личном чате. Для отчётов с периодом бот предлагает готовые варианты.
- `/help` — справка по командам.
- `/admin` — все отчёты, тестовые запуски и журнал для ролей editor и admin.
- `/add` — зарегистрировать чат для рассылок. Управление чатами и кронами доступно admin и editor с полномочием `manage_delivery`.

Бот проверяет права привязанной учётки при каждой команде и каждом нажатии кнопки. Если `alerts.chat_id` пуст,
алерты приходят в личные чаты активных администраторов с привязанным Telegram и актуальными правами.

## HTTP API

Публичный HTTP API отдаёт сгенерированные отчеты по публичной ссылке. Спецификация — в [`swagger.yaml`](swagger.yaml).

- `GET /api/v1/public/report/{token}` — скачать сгенерированный отчёт по токену публичной ссылки.

Ссылками можно управлять в ЛК и через CLI:

```bash
# ссылка на неделю (без -ttl или с -ttl 0 — бессрочная)
sbot ctl link create -config config/local.yaml -report my_report -ttl 168h
sbot ctl link list   -config config/local.yaml [-report my_report]
sbot ctl link revoke -config config/local.yaml <uuid>
```

Истёкшая или отозванная ссылка, а также ссылка на выключенный или архивный отчёт отвечает `410 Gone`.

Настройки сервера — секция `http` в конфиге (`host`, `port`, таймауты, лимиты на размер тела/заголовков). Эндпоинт не
требует аутентификации — не используйте его для отчетов с чувствительными данными без дополнительной защиты на уровне
сети/прокси.

[Настройка журналов обратного прокси для публичных ссылок](docs/system/v2-release.md#публичные-ссылки-за-обратным-прокси).

## Деплой

Релиз автоматизирован через Ansible — см. [`deploy/README.md`](deploy/README.md). Поддерживаются два способа запуска
на сервере поверх одного и того же бинарника:

```bash
# Systemd-сервис на сервере
ansible-playbook -i deploy/ansible/inventory.ini deploy/ansible/deploy-systemd.yml

# Docker-контейнер на сервере (docker compose)
ansible-playbook -i deploy/ansible/inventory.ini deploy/ansible/deploy-docker.yml
```

Продовый PostgreSQL должен быть развёрнут отдельно — деплой его не поднимает.

## Отчёты и обработка

Определение отчёта содержит `schema_version: 2` и массив `nodes`. Узлы связываются по ID через `inputs` и обмениваются типизированными таблицами. `xf.sql` выполняет запросы в DuckDB, `xf.lua` обрабатывает данные скриптом, `qa.assert` проверяет результат. Узел `snk.report` задаёт раскладку и форматы результата. Для SMTP получатель может задавать шаблон письма.

Скопировать пример DSL v2 и проверить его можно через CLI.

```bash
./sbot ctl create -out example-v2.json
./sbot ctl validate -report example-v2.json
```

[Спецификация DSL v2](openspec/specs/report-dsl-v2/spec.md), [ТЗ системы](docs/system/requirements.md) и [ТЗ экспорта](docs/export/requirements.md) описывают схему, компоненты и раскладку.

### Параметры отчёта

Массив `parameters` объявляет типы и ограничения входных значений отчёта. Например, параметр `region` может принимать два значения и по умолчанию равен `msk`.

```json
{
  "parameters": [
    {"name": "region", "type": "string", "enum": ["msk", "spb"], "default": "msk"}
  ]
}
```

Поддерживаются `string`, `integer`, `number`, `boolean`, `date` (`YYYY-MM-DD`) и `datetime` (RFC 3339). Крон и бот используют значения по умолчанию. Если у обязательного параметра (`required: true`) нет `default`, `ctl apply` отклоняет привязку к крону, а бот сообщает, что отчёт запускается только из ЛК.

CEL-выражение параметра источника может ссылаться на `=params.region`, а условие `evaluation` — на `params.region`. В Lua то же значение доступно через таблицу `params` для чтения. DuckDB получает значения в типизированной однострочной таблице `_params`. Отсутствующий необязательный параметр в SQL имеет значение `NULL`.

### Период

Поле `uses_period` управляет выбором периода в Telegram. По умолчанию оно включено. Поле `default_period` (по умолчанию `today`) задаёт период для запуска по cron и кнопки «▶️ Запустить».

| Период | Начало включительно | Конец не включительно |
|--------|---------------------|-----------------------|
| `today` | Сегодня 00:00 | Завтра 00:00 |
| `yesterday` | Вчера 00:00 | Сегодня 00:00 |
| `week` | 00:00 семь дней назад | Сегодня 00:00 |
| `month` | Первый день прошлого месяца 00:00 | Первый день текущего месяца 00:00 |

Время считается в часовом поясе процесса.

При `uses_period: true` границы доступны в Lua как `params.period_from` и `params.period_to`, а в SQL как столбцы `TIMESTAMPTZ` таблицы `_params`. Например, запрос `xf.sql` отбирает заказы по региону и периоду запуска.

```sql
SELECT orders.*
FROM orders CROSS JOIN _params AS p
WHERE orders.region = p.region
  AND orders.created_at >= p.period_from
  AND orders.created_at < p.period_to
```

### Дедупликация

При `"dedup": true` запуск по cron пропускает отправку, если итоговые таблицы совпадают с последним успешным запуском `cron` или `manual`. В журнале этот запуск получает статус `skipped` и причину `duplicate`. Успешный запуск `manual` обновляет хеш сравнения.

## Структура проекта

```text
cmd/bot/                 основной сервис (sbot)
internal/collector/      сборщики (Metabase, Jira, AppMetrica, Zabbix)
internal/pipeline/       исполнение графа DSL v2
internal/processor/      исполнение Lua и работа с DuckDB
internal/export/         формирование артефактов из layout
internal/delivery/       доставка (Telegram, Max, SMTP, SMB)
internal/generator/      генерация отчетов
internal/sheduler/       планировщик
internal/tg_bot/         логика Telegram-бота
internal/cli/            реализация команд CLI
migrations/              миграции БД
```

## Разработка

```bash
CGO_ENABLED=1 go build ./...
go test ./...
go tool golangci-lint run
```

Для браузерных тестов экспорта нужны Chromium или Chromium Headless Shell, шрифт Liberation Sans и утилиты Poppler `pdftoppm` и `pdftotext`. Сравнение форматов проверено на Fedora 44 с Chromium Headless Shell 153.0.8010.36, Liberation Sans 2.1.5 и Poppler 26.01.0.

Запускайте тесты от обычного пользователя с включённой песочницей Chromium. Команда найдёт браузер в `PATH`.

```bash
task test:chromium
```

На Fedora для Chromium Headless Shell можно задать путь явно.

```bash
EXPORT_CHROMIUM_PATH=/usr/lib64/chromium-browser/headless_shell task test:chromium
```

Чтобы сохранить изображения различий при сбое проверки единого вида, запустите тесты с флагом `-artifacts`. Путь к изображению появится в выводе теста.

```bash
go test -tags chromium ./internal/export -run 'TestKitchen' -artifacts -outputdir "$(mktemp -d)"
```

## Примечания

- В репозитории есть локальные файлы `config/local.yaml`, `config/local_docker.yaml`, `.env`, `reports/` и тестовые SQL-данные. Перед запуском проверьте, что секреты и адреса соответствуют вашему окружению.
- Основной бинарник называется `sbot`.
- В контейнере Chromium и шрифт Liberation Sans установлены для рендера отчётов. Для запуска Chromium политика контейнера должна разрешать создание пространств имён, используемых его песочницей.
