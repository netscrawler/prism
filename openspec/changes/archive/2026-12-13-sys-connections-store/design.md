# Design

## Context

- Коллекторы создаются в `internal/app/module_collectors.go` из секций конфига: `postgres.New(cfg.Databases)`, `prometheus.New(cfg.Prometheus, cfg.Grafana)`, `grafana.New(cfg.Grafana)`, `zabbix.New(cfg.Zabbix)`, `httpcoll.New(cfg.HTTPSources, secrets)`, `metabase.New(cfg.MetabaseDomain)`, `jira.New(cfg.Jira)`, `appmetrica.NewCollector(&cfg.AppMetrica)`. Структуры конфигов уже помечают секретные поля типом `secret.String`.
- `secret.Cipher` (AES-256-GCM, AAD) и `store.SecretStore` — существующее шифрование секретов `ctl secret`.
- Сейчас имя источника задаётся в `card_uuid` запроса v1; это остаётся до S2.3.
- Предпосылки: архивированы ЛК-1…ЛК-3. Перед apply сверить с кодом (`/opsx:update`).

## Goals / Non-Goals

**Goals:** хранение, провайдер настроек с ревизиями, режимы config/db, импорт.

**Non-Goals:** API ЛК (S1.2), проверка соединения (S1.3), фиксация ревизии в снимке запуска (L7.2).

## Decisions

### D1. Реестр видов
`internal/connection/kinds.go`: вид → Go-тип конфига коллектора (`postgres.Config`, `prometheus.Config`, `prometheus.GrafanaConfig`, `zabbix.Config`, `httpcoll.Config`, `metabaseConfig{Domain}`, `jira.Config`, `appmetrica.Config`) + функция проверки вида. JSON Schema строится рефлексией по тегам `json`, поля `secret.String` уходят в `secrets` и помечаются `x-secret: true`. Тот же реестр позже использует реестр компонентов (S2.1). Ручное описание схем отвергнуто: разошлось бы с конфигом.

### D2. Хранение
`connections(id uuid, name text, kind text, properties jsonb, secrets bytea null, revision bigint, updated_at, updated_by_id uuid null, updated_by_login text, UNIQUE (kind, name))`. Имя неизменяемо и уникально в пределах вида. `secrets` — JSON секретных полей, зашифрованный `Cipher` с AAD `name|kind`. Расшифрованные значения регистрируются в `secret.Register`.

### D3. Провайдер
`connection.Provider.Get(ctx, kind, name) (Snapshot{Revision, Config any}, error)` — общий вход для коллекторов. Реализации: `configProvider` (секции конфига, ревизия 0) и `dbProvider` (кэш по `(kind, name)` с ревизией; перечитывание при несовпадении ревизии в БД, проверка ревизии одним лёгким запросом на сбор). Режим выбирается при старте по `count(*) > 0` в `connections`. Переключение режима — только рестартом (в ЛК импорт тоже через ctl).

### D4. Коллекторы
Конструкторы получают `Provider` вместо map из конфига; в `Fetch` берут `Snapshot` по имени из `card_uuid`. `postgres` держит пулы в `map[name]{revision, pool}`: при новой ревизии создаёт новый пул, старый закрывает после завершения текущих запросов (`pgxpool.Close` ждёт возврата соединений; вызывается в горутине). Проверки вида, которые сейчас идут при старте (`prometheus` с двумя вариантами, `zabbix` без токена), переезжают в функцию проверки вида и вызываются при сохранении подключения и при старте в режиме конфига.

### D5. Импорт
`ctl connections import`: в одной транзакции для каждой пары `(kind, name)`: нет записи — вставить; содержимое совпадает (сравнение расшифрованных значений) — пропустить; иначе — ошибка всей команды без изменений. Каждая секция-синглтон импортируется как `default` своего вида. Аудит `ctl`.

## Risks / Trade-offs

- [Лишний запрос ревизии на каждый сбор] → лёгкий `select revision` по индексу; запросов на запуск — единицы.
- [Старт без `SECRETS_KEY` в режиме БД] → явная ошибка старта (спека), лучше, чем падение на первом отчёте.

## Migration Plan

1. Накатить миграцию, выкатить бинарник — работает режим конфига.
2. `sbot ctl connections import`, рестарт — режим БД, предупреждение о секциях конфига.
3. Удалить секции подключений с паролями из конфига.
