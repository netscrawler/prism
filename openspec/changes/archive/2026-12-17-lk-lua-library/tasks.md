# Tasks

> Проверка после каждой задачи: `CGO_ENABLED=1 go build ./... && go test <затронутые пакеты> && go tool golangci-lint run --new-from-rev=HEAD`.
> Предусловие: ЛК-7, S5.1, EXP-5, EXP-6 в архиве. Ponytail full. Сгенерированный код не править.

## 1. Хранение и компиляция

- [x] 1.1 Миграция `NNN_script_versions.sql` (`revision`, `script_versions`, `script_names`) в `sqlc.yaml`, `task generate`; пометка о ручном накате. Проверка: `go build ./...`.
- [x] 1.2 Компиляция без исполнения (D1). Тесты: ошибка со строкой; скрипт с `os.exit` компилируется и не исполняется. Проверка: `go test ./internal/processor/lua/...`.

## 2. Сервис и маршруты

- [x] 2.1 Сервис скриптов (D2) и `ctl script` через него (D3); места использования через `internal/deps`. Тесты A21: viewer и editor не меняют библиотеку; откат проходит компиляцию; удаление используемого — 409; имя удалённого занято. Проверка: `go test ./internal/service/... ./internal/cli/...`.
- [x] 2.2 OpenAPI `lk/scripts`, версии, diff, rollback; обработчики с правами, `If-Match`, аудитом. Проверка: `go test ./internal/api/http/...` и контрактный тест.

## 3. Интеграция

- [x] 3.1 Полная проверка `CGO_ENABLED=1 go build ./... && go test ./... && go tool golangci-lint run`, вывод приложить. A21 закрыт.
- [x] 3.2 `/security-review` (LK-LUA-05: код песочницы), замечания устранены.

На PostgreSQL 9.6.24 прошли сборка, полный набор тестов без кэша (71 пакет с тестами) и линтер (0 замечаний). Проверки A21 охватывают HTTP, CLI и компилятор. Ревью безопасности подтвердило проверку прав, транзакции аудита и удаления, видимость зависимостей и диагностику Lua без фрагментов исходника.

## Workflow follow-up

- `code-simplifier` на изменённых файлах, затем повторная проверка.
- `/opsx:archive`, затем коммит `feat(lk): библиотека Lua-скриптов`.
- На существующей БД вручную накатить `migrations/init.sql/025_script_versions.sql` перед запуском новой версии. Перед накатом проверить совпадения имён:

  ```sql
  select array_agg(name order by name collate "C")
  from lua_scripts
  group by lower(translate(name, U&'\212A\017F', 'ks') collate "C")
  having count(*) > 1;
  ```

  При совпадениях миграция откатывается целиком. Конфликты нужно разрешить вручную с учётом точных ссылок `script_name`.
