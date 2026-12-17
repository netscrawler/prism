# План работ: ЛК, система v2 и экспорт v2

Веб-интерфейс вынесен в [отдельный план OpenSpec F01–F43](superpowers/plans/2026-12-18-ui.md). Его основа — [ТЗ UI](ui/requirements.md), [приёмка](ui/acceptance.md) и [матрица операций API](ui/api.md).

Редакция 2026-10-25. Источники: `docs/api/requirements.md` (API, A01–A38), `docs/system/requirements.md` (SYS, S01–S12), `docs/export/requirements.md` (EXP, E01–E15). Документы сверены между собой (раздел 28 ТЗ ЛК).

После перехода на управление через веб-API команда `ctl` исключена из поставки. Идентификаторы завершённых этапов оставлены для связи с архивом OpenSpec. Актуальный порядок запуска и обновления приведён в [инструкции для v2](system/v2-release.md).

Каждая строка ниже — одно openspec-изменение: `/opsx:propose <id>` → `/opsx:apply` → `/opsx:archive` → коммит. Этапы ТЗ (ЛК-1…9, SYS-1…5, EXP-1…6) разбиты на изменения, каждое из которых отдельно проходит build, test и lint.

## Как пользоваться

- Изменения идут строго по порядку раздела «Порядок». Параллельная работа — только по явному решению пользователя (правила агента).
- Промпт для propose: `/opsx:propose <id>` + «требования: <столбец Требования> из docs/…/requirements.md, приёмка: <столбец Приёмка>». Решения ТЗ и итоги grilling переносятся в `design.md` изменения.
- В столбце «Приёмка» `X ч. → Y` означает, что сценарий X проверяется в объёме готовых функций, а остаток переносится в `tasks.md` изменения Y. Сценарий без «ч.» закрывается полностью.
- **Миграция** — новый `migrations/init.sql/NNN_*.sql`, добавленный в `schema` в `sqlc.yaml`, и пометка в `tasks.md` о ручном накате на БД разработки (API-NFR-04).
- **SR** — `/security-review` перед archive.

Сквозные правила для каждого изменения (раздел 15 ТЗ ЛК):
- OpenAPI для новых маршрутов пишется до обработчиков (API-HTTP-12).
- События аудита появляются вместе с функцией, а не на этапе 9.
- Новые настройки сразу документируются в `config.example.yaml`; невалидные значения не заменяются молча (API-OPS-03, SYS-OPS-01).
- В логах, трейсах и метках метрик нет секретов, данных отчётов, имён отчётов и логинов (API-SEC-03, API-OPS-02).
- Перед archive: `code-simplifier`, затем `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`.

## Порядок

```
L1.1…L1.6 → L2.1…L2.3 → L3.1…L3.2 → S1.1
→ E1.1…E1.7 → E2.1…E2.3 → E3.1
→ S2.1…S2.7 → S1.2…S1.3 → S3.1 → L4.1…L4.2 → L5.1…L5.3 → S4.1 → L6.1…L6.4
→ L7.1…L7.2 → L7.2a → L7.3…L7.8 → S5.1 → E5.1…E5.2 → E6.1…E6.3 → L8.1 → L9.1…L9.4
```

Блок E1–E3 по ТЗ можно начинать сразу, он не зависит от ЛК. Если пользователь решит вести его параллельно с L1–S1 в отдельном worktree, общий для обоих треков файл — только `go.mod`.

Решение пользователя (2026-12-13): управление подключениями реализуется сразу для v2. S2.2 добавляет поиск декларативных зависимостей в DSL v2. S1.2 подключает его к API после завершения SYS-2, затем S1.3 добавляет проверку соединения.

## EXP-1…EXP-3: движок экспорта

Код берётся из ветки `exportV2` по разделу 21 ТЗ экспорта. Переносятся только перечисленные там пакеты, без legacy-путей.

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| E1.1 `exp-layout-model-registry` | Типизированная таблица, модель layout, реестр блоков и видов графиков, JSON Schema из реестра, палитра | EXP-TBL-01, EXP-TBL-04, EXP-LAY-01..04, EXP-BLK-01..08 (схема), EXP-CHT-01..03 (схема), EXP-REG-01..02, EXP-NODE-01..04, EXP-STY-01 | E01 ч. → E1.2 | — | — |
| E1.2 `exp-layout-validator` | `Validate(layout, input_tables, formats)`, компиляция CEL, ошибки с JSON Pointer | EXP-ENG-04, EXP-ERR-02, EXP-CEL-01..02 | E01 | — | — |
| E1.3 `exp-format-value` | `FormatValue` и формат Excel для каждого сочетания, локаль ru, часовой пояс | EXP-FMT-01..03, EXP-TBL-05 | E04 | — | — |
| E1.4 `exp-resolved-document` | Разрешённый документ: sort/limit/group/totals, metric, раскраска, шкала, мини-бар, подстановки, лимиты, ошибки блоков (перенос `condfmt`, `evaluator/rows.go`) | EXP-CND-01..03, EXP-LIM-01..02, EXP-ERR-01 | — (фикстуры) | — | — |
| E1.5 `exp-html-render` | Html: сетка, вкладки, table/metric/text/heading/divider, ограниченный markdown, экранирование, встроенный стиль и шрифт, хеши скриптов для CSP | EXP-SEC-01..02, EXP-STY-02, EXP-DSH-08 (хеши), EXP-OUT-02 (html) | E02 ч. → E1.6 | — | ✓ |
| E1.6 `exp-html-charts` | 14 видов графиков на встроенном ECharts вместо Chart.js | EXP-CHT-01 (рендер) | E02 ч. → E5.2 (CSP-заголовки) | — | ✓ |
| E1.7 `exp-chromium-pdf-png` | Пул chromium без сети, пагинация по измеренным высотам, pdf и png, `Render()`, имена артефактов | EXP-OUT-01, EXP-OUT-03, EXP-SEC-03..04, EXP-ENG-01..03 | E03 | — | ✓ |
| E2.1 `exp-xlsx-report-sheet` | Лист «Отчёт» по вкладкам и листы данных | EXP-XLS-01..02 | E05 | — | — |
| E2.2 `exp-xlsx-charts` | 9 нативных диаграмм и картинки для 5 остальных | EXP-XLS-03..04 | E06 | — | — |
| E2.3 `exp-csv-text` | Csv по блокам, text с разметкой Telegram | EXP-OUT-02 (csv, text), EXP-OUT-04 | E07 | — | — |
| E3.1 `exp-visual-parity` | Фикстура-«кухня», сравнение png/pdf/xlsx | EXP-OUT-01 (проверка) | E08 | — | — |

## ЛК-1: основа API и вход

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L1.1 `lk-api-foundation` | `/api/v1`, формат ошибок, пагинация, request_id, лимиты тела, `web.enabled`, каркас OpenAPI и тест «маршруты = OpenAPI» | API-HTTP-01..05, API-HTTP-08..13, API-NFR-01..04, API-OPS-03, API-OPS-07 | A15 ч. → L9.4 | — | ✓ |
| L1.2 `lk-audit-revision-base` | Транзакционный аудит, revision/ETag/If-Match | API-AUD-01..02, API-AUD-06, API-LIFE-04, API-LIFE-17 | A22 ч. → L9.1 | ✓ | ✓ |
| L1.3 `lk-local-accounts` | Учётки local, argon2id, первый администратор при запуске ЛК, блокировка, rate-limit, trusted_proxies | API-LOC-01..03, API-LOC-06..07, API-SEC-01..03, API-AUTH-01, API-AUTH-07 | A01 ч. → L1.6 | ✓ | ✓ |
| L1.4 `lk-sessions-csrf` | Сессии, cookie, CSRF и Origin, вход/выход, свои сессии, лимит 20, `auth/me` | API-SES-01..06, API-AUTH-04, API-USR-06 | A02 ч. → L1.5 | ✓ | ✓ |
| L1.5 `lk-api-tokens` | API-токены, Bearer, ограничения способа входа | API-TOK-01..04, API-AUTH-05..06, API-AUTH-09 | A02, A03 ч. → L1.6 | ✓ | ✓ |
| L1.6 `lk-rbac-passwords` | Матрица ролей, 404 для скрытого, смена и сброс пароля | API-ROLE-01..04, API-ROLE-07, API-LOC-04..05, API-AUTH-02 | A01, A03, A04 ч. → L9.4 | — | ✓ |

## ЛК-2: учётки, группы, LDAP

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L2.1 `lk-users-groups` | CRUD учёток и групп, полномочия, последний local-admin, отключение | API-USR-01..04, API-GRP-01..03, API-ROLE-05..06, API-LDAP-09, API-AUTH-03 | A06 ч. → L2.3, A33 ч. → L2.3 | ✓ | ✓ |
| L2.2 `lk-ldap-login` | LDAP-вход по TLS, objectGUID, вложенные и primary-группы, tombstone | API-LDAP-01..04, API-LDAP-07..08, API-LDAP-13 | A05 ч. → L2.3 | ✓ | ✓ |
| L2.3 `lk-ldap-mappings-sync` | Сопоставления и их preview, фоновая перепроверка, срок 24 ч, защита от гонок | API-LDAP-05..06, API-LDAP-10..12, API-USR-05, API-AUTH-08 | A05, A06 ч. → L7.7, A33 ч. → L3.2 | ✓ | ✓ |

## ЛК-3: Telegram на учётках

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L3.1 `lk-telegram-link` | Коды привязки, `/link`, отвязка | API-TG-01..02, API-TG-07..08 | A07 ч. → L3.2 | ✓ | ✓ |
| L3.2 `lk-bot-on-accounts` | Бот работает по учёткам и правам, управление пользователями убрано, админ-уведомления | API-TG-03..06, API-TG-09 | A07, A33 | ✓ | ✓ |

## SYS-1: подключения

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| S1.1 `sys-connections-store` | Подключения в БД, шифрование секретных полей, revision, пул postgres, режим config/db, импорт старым бинарником | SYS-CON-01..02, SYS-CON-05..06, SYS-OPS-02 | S01, S02 ч. → S1.2 | ✓ | ✓ |
| S1.2 `sys-connections-api` | Маршруты API-CONN, места использования и `resource_in_use` по DSL v2, `managed_by_config` | API-CONN-01, API-CONN-03, SYS-CON-03 | S02 ч. → S5.1 (снимок и превью), A34 ч. → S1.3 | — | ✓ |
| S1.3 `sys-connection-test` | Проверка соединения, лимит 10/мин, аудит | SYS-CON-04, API-CONN-02 | S03, A34 | — | ✓ |

## SYS-2 + EXP-4: граф v2

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| S2.1 `sys-dsl-v2-registry` | Реестр компонентов, модель и JSON Schema DSL v2, валидатор графа, `uses_period`, `x-ui`, свойства `snk.report` из реестра экспорта | SYS-DSL-01..05, SYS-CMP-01..06 (схемы), SYS-EXP-01..03, API-LIFE-10 | S04, S12 | — | — |
| S2.2 `sys-v2-schema-ctl` | Хранение отчётов v2, только DSL v2, отказ старта на БД v1, `resource_in_use` подключений по DSL v2 (SYS-CON-03) | SYS-DSL-06, SYS-MIG-02..03, API-MIG-03 | S05 ч. → S2.5, A35 ч. → L6.1 | ✓ | — |
| S2.3 `sys-graph-executor` | Топологическое исполнение, один DuckDB в каталоге запуска, типизированные таблицы, источники как компоненты, `xf.sql`, `pruned` | SYS-ENG-01..03, SYS-ENG-06, SYS-CMP-02 (исполнение), EXP-TBL-02, EXP-TBL-02a | S06 | — | — |
| S2.4 `sys-lua-assert-nodes` | `xf.lua` с `outputs`, `qa.assert`, коды ошибок узлов, конфликт имён | SYS-CMP-03..04 (исполнение), SYS-ENG-02, SYS-ENG-05, EXP-TBL-03 | S07 ч. → S2.5 | — | ✓ |
| S2.5 `sys-snk-report-node` (EXP-4) | Узел `snk.report` вызывает `Render`, evaluation и хеш dedup v2 над итоговым набором, доставка артефактов | SYS-ENG-04, SYS-EXP-04, EXP-DLV-01..02 | E09, S05, S07 | — | — |
| S2.6 `sys-node-telemetry` | Телеметрия узлов в журнале, метрики, `node_id` в логах | SYS-TEL-01..04 | S08 ч. → L7.2 (`dependency_changed`) | ✓ | — |
| S2.7 `sys-remove-v1` | Удаление исполнения v1, старого экспортёра, шаблонов экспорта, wkhtmltopdf, `cmd/live-server` | SYS-MIG-01 | — | — | — |

Решение пользователя для S2.2 (2026-10-25): схема v2 собирается новым набором `migrations/init.sql` (старые файлы заменяются); изменения после S2.2 добавляют `NNN`-файлы в этот набор.

## SYS-3: параметры

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| S3.1 `sys-report-parameters` | Объявления, одна функция проверки, `_params` и `params` с периодом (в том числе глобальная таблица в Lua), бот, запрет для крона и публичной ссылки | SYS-PAR-01..04 | S09 ч. → L7.7, A36 ч. → S5.1 | — | ✓ |

`options_from` здесь только объявляется и валидируется. Исполняется он в E6.2.

## ЛК-4: чтение отчётов и контракты редактора

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L4.1 `lk-reports-read` | Список и отчёт с проекцией по роли, видимость, безопасная проекция viewer | API-RPT-01..04, API-JOB-15, API-LIFE-02 | A08 ч. → L4.2 | ✓ | ✓ |
| L4.2 `lk-editor-contracts` | `schema/report`, `dictionaries`, `components`, общий набор примеров | API-DICT-01..03, API-CMP-01, API-LIFE-15 | A08, A35 ч. → L6.1 | — | — |

## ЛК-5: общие сущности, секреты, планировщик

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L5.1 `lk-shared-entities` | CRUD получателей (с email-шаблоном), чатов и кронов, места использования, `resource_in_use` | API-ENT-01..04, API-ENT-06..07, API-LIFE-06..07, API-LIFE-14 | A11 ч. → L7.2, A27 ч. → L6.3 | ✓ | — |
| L5.2 `lk-secrets-api` | Секреты через API, правила host | API-SECR-01..02 | A11 ч. → L7.2 | — | ✓ |
| L5.3 `lk-scheduler-apply` | Долговечное применение расписаний ≤5 с, сверка, правила cron | API-RPT-10, API-ENT-05, API-SCH-01..04 | A12 ч. → L6.3, A18 ч. → L7.1 | ✓ | — |

## SYS-4: правила алертов

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| S4.1 `sys-alert-rules` | Правила, cooldown, recovered, запасной путь API-TG-09 | SYS-ALR-01..04, API-ALR-01 | S10, A37 | ✓ | — |

## ЛК-6: запись отчётов

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L6.1 `lk-reports-write` | Создание, правка, validate, реестр имён, If-Match | API-RPT-05..08, API-LIFE-01, API-LIFE-09, API-LIFE-11..13, API-LIFE-16 | A09 ч. → L6.3, A26 ч. → L6.3, A35 | ✓ | — |
| L6.2 `lk-report-versions` | Версии, diff, откат | API-VER-01..04, API-LIFE-05 | A10 ч. → L6.3 | ✓ | — |
| L6.3 `lk-report-lifecycle-access` | Архив, восстановление, удаление, копия, доступ и `publish_reports` | API-RPT-09, API-RPT-11..12, API-LIFE-03 | A09, A10 ч. → L7.2, A12, A26, A27 ч. → L7.7 | ✓ | ✓ |
| L6.4 `lk-ctl-bot-write` | Запись через ЛК, аудит, пути записи бота | API-LIFE-08, API-AUD-05 | A13 | — | — |

## ЛК-7: запуски, файлы, доставка, публичные ссылки

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L7.1 `lk-run-queue` | Долговечная очередь и состояния, лимиты, восстановление после рестарта, единственный исполнитель | API-JOB-01, API-JOB-07..08, API-JOB-16 | A14 ч. → L7.2, A18 | ✓ | — |
| L7.2 `lk-run-create` | `POST runs`: file/telegram/test/manual, снимок с рассчитанным периодом, ревизиями подключений и параметрами, Idempotency-Key, перепроверки прав, evaluation/dedup по режимам, бот | API-RUN-01..04, API-RUN-06, API-JOB-02, API-JOB-05..06, API-JOB-09, API-JOB-14, API-TG-10 | A11, A14, A19 ч. → L7.5, A25 ч. периоды, A28, S08 | ✓ | ✓ |
| L7.2a `sys-connections-db-only` | PostgreSQL как единственный источник подключений, удаление файловой схемы и импорта | SYS-CON-06, SYS-OPS-02, API-CONN-03 | S01 и A34 в части источника подключений | — | ✓ |
| L7.3 `lk-run-period-journal` | Журнал и статус по ролям с сохранённым периодом, `artifacts: []` | API-RUN-05, API-JOB-03..04, API-JOB-13 | — | — | ✓ |
| L7.4 `lk-artifact-storage` | Хранилище артефактов, метаданные в журнале, квоты, каталог запуска, очистка, скачивание | API-JOB-11..12, API-JOB-19 (квоты) | A17, A32 ч. → L7.6 | ✓ | — |
| L7.5 `lk-delivery-intents` | Намерения доставки, поадресные статусы в журнале, unknown → interrupted, итоги запуска | API-JOB-10, API-JOB-17..18 | A16, A19, A29, A30 | ✓ | — |
| L7.6 `lk-run-cancellation` | Настоящее прерывание DuckDB и Lua, освобождение слота | API-JOB-19 (прерывание) | A32 | — | ✓ |
| L7.7 `lk-public-links` | Ссылки и публичный GET для отчётов без дашборда | API-LNK-01, API-PUB-01..04 | A20, A06, A27, S09 | ✓ | ✓ |
| L7.8 `lk-message-cleanup` | Обязательства очистки отправленных сообщений | API-SCH-05 | A31 | ✓ | — |

## SYS-5, EXP-5, EXP-6: предпросмотр и дашборды

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| S5.1 `sys-node-preview` | `POST runs/preview`, только предки узла, html для `snk.report` | SYS-PRV-01..02, API-RUN-07 | S11, S02, A36, E10 | — | — |
| E5.1 `exp-dashboard-history` | Версии дашборда с картой кликов, срок и квота, итог manual/cron | EXP-DSH-01..05 | E11 ч. → E5.2 | ✓ | — |
| E5.2 `exp-dashboard-routes` | Маршруты версий, CSP-заголовки, публичная ссылка на дашборд | EXP-DSH-06..08 | E02, E11, E12, A38 | — | ✓ |
| E6.1 `exp-live-view` | Запуск `view`, кеш и склейка, лимиты и пропуск в очереди, маршрут `/live` | EXP-LIVE-01..02, EXP-LIVE-05..06 | E13, E14 | ✓ | ✓ |
| E6.2 `exp-param-options` | `options_from` и маршрут вариантов параметра | EXP-LIVE-03 | E15 ч. → E6.3 | — | — |
| E6.3 `exp-dashboard-clicks` | `on_click`: postMessage, маршрут клика, проверка `open_report` при сохранении, клики в версиях | EXP-LIVE-04, EXP-BLK-08 (исполнение) | E15 | — | ✓ |

## ЛК-8 и ЛК-9

| id | Что | Требования | Приёмка | Миграция | SR |
|---|---|---|---|---|---|
| L8.1 `lk-lua-library` | Библиотека Lua: CRUD, компиляция, версии, зависимости | API-LUA-01..05 | A21 | ✓ | ✓ |
| L9.1 `lk-audit-view-retention` | Просмотр аудита и его очистка | API-AUD-03..04 | A22 | — | — |
| L9.2 `lk-ops-status-metrics` | `system/status`, метрики, расписание очисток | API-OPS-01..02, API-OPS-04, API-HTTP-06, SYS-OPS-01 | A24 ч. → L9.4 | — | — |
| L9.3 `lk-clean-install-backup` | Чистая установка v2, backup и restore | API-MIG-01..02, API-OPS-05 | A23, A25 | — | — |
| L9.4 `lk-acceptance-load` | Нагрузочный профиль, полный прогон A01–A38, S01–S12, E01–E15 | API-OPS-06, API-HTTP-07 | A04, A15, A24 | — | — |

## Существующие спецификации openspec

Изменение, которое меняет поведение, правит или удаляет соответствующую спецификацию из `openspec/specs/`:

- `report-period` — S2.1 (`uses_period`), S3.1 (период в SQL и Lua), L7.2;
- `public-report-links` — L7.7, E5.2;
- `report-dedup` — S2.5;
- `report-failure-alerts` — S4.1;
- `db-secrets`, `config-secrets` — S1.1, L5.2;
- `report-run-journal` — L7.1, S2.6;
- `delivery-retry` — L7.5: автоматический повтор допустим только при известной ошибке, не после unknown (API-JOB-10);
- `admin-test-run` — L3.2, L7.2;
- `http-collector`, `postgres-collector`, `prometheus-collector`, `zabbix-collector`, `grafana-alerts-collector` — S2.3 (источники как компоненты на подключениях);
- `service-observability` — S2.6, L9.2.

## Что не входит в план

Фронтенд, push и деплой, `deploy/` и CI. Перед общим выпуском нужен smoke-тест с реальным AD (раздел 24 ТЗ ЛК): нужен тестовый AD, без рабочих учётных данных.
