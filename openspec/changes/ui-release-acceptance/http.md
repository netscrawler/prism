# F43 · Проверки HTTP 20 декабря 2026 года

Отдельная база PostgreSQL 9.6.24 с миграциями 001–026, чистая сборка Prism из `6609618f`. Локальные учётки admin и viewer, без AD. Временный клиент Node выполнял запросы к HTTP API с сессиями, CSRF и проверкой статусов. Для публичных URL использован клиент без сессии. Интервал прогона 17:26–17:38 МСК. Браузер и тема к этим замерам неприменимы. [Браузерные проверки](report.md) выполнялись отдельно.

Проверены все 113 пар [матрицы](../../../docs/ui/api.md). В 107 строках получен хотя бы один ответ 2xx. Это не означает полного прохождения соответствующих сценариев U. В таблице приведены уникальные статусы по роли и максимальное время запроса с чтением тела в миллисекундах. Прочерк означает отсутствие замера. Префикс путей `/api/v1`. Заголовки, значения секретов, тела запросов и идентификаторы стенда исключены.

## Контрольные действия и последствия

- U05–07, U36. После смены начального пароля viewer открыл второй сеанс. В списке было две записи. После завершения второго сеанса осталось одно подключение, второй клиент получил 401. После выхода текущий клиент тоже получил 401. Два токена отозваны по очереди владельцем и администратором. Списки не вернули выданные значения. Два кода Telegram различались, удаление привязки проверено без связанного чата. После изменения имени пользователя устаревшая ревизия дала 409, новое имя сохранилось. После удаления чтение вернуло 404.
- U25–28. Viewer не смог создать отчёт и получил 404 для закрытого. Администратор сохранил второй заголовок, получил 409 при старой ревизии, перечитал новый заголовок, сравнил версии 1 и 2 и откатом вернул первый заголовок. Копия была выключена. Архивирование, восстановление и повторное архивирование проверены чтением признака archived. Копия удалена. По публичным ссылкам получены HTML и CSV, после отзыва третья ссылка вернула 410. [Проверка содержимого](../../../frontend/e2e/sharing.spec.ts) повторена при включённом и выключенном кабинете.
- U10–12, U14–15, U24, U44. Повтор manual с тем же ключом дал тот же адрес статуса, запуск завершился успешно. Прочитан файл предпросмотра. После выдачи общего доступа проверено all=true. Зритель прочитал список версий и HTML, клик по первой строке вернул Омск (Omsk), варианты параметра включали Moscow. Запрос live вернул 202, чтение статуса с X-View-Wait дало 202, затем 200. По полученному адресу открыт HTML с Moscow.
- U29–35, U37. Проверены PostgreSQL, секрет, Lua-скрипт, неактивный чат tg, получатель email на домене .invalid, выключенные расписание и правило, группа. После PUT старая ревизия дала 409, повторное чтение показало новую ревизию. Для скрипта дополнительно проверены история, сравнение и восстановление исходного кода. Удаление проверено повторным GET с ответом 404 на отдельных незанятых объектах. Внешней доставки не было.
- U37. LDAP выключен. Для admin списки доступны, создание и предпросмотр вернули 503. Чтение отсутствующего сопоставления и удаление отсутствующего запрета дали 404, изменение и удаление без If-Match дали 428. Это шесть строк без успешного результата. Настоящие записи AD не создавались.
- U38, U41–42. Проверена доступность каталога компонентов, схемы, справочников, аудита и состояния для admin и запрет для viewer. Полнота полей, сочетания фильтров, пагинация и повтор всех отказов по каждой роли остаются открытыми.

## Ответы сервера

| Операция | Сценарий | admin | viewer | Без сессии | Макс., мс |
|---|---|---|---|---|---:|
| `GET /openapi.yaml` | U01 | — | — | 200 | 20 |
| `GET /public/report/{token}` | U28 | — | — | 200, 410 | 100 |
| `POST /auth/login` | U05, U41 | 200 | 200 | — | 664 |
| `POST /auth/logout` | U06 | — | 204 | — | 7 |
| `GET /auth/me` | U06, U41 | 200 | 200, 401 | — | 14 |
| `GET /auth/sessions` | U06 | 200 | 200 | — | 8 |
| `DELETE /auth/sessions/{session_id}` | U06 | — | 204 | — | 9 |
| `GET /auth/tokens` | U07 | 200 | 200 | — | 7 |
| `POST /auth/tokens` | U07 | — | 201 | — | 12 |
| `POST /auth/telegram-link` | U07 | — | 201 | — | 14 |
| `DELETE /auth/telegram-link` | U07 | — | 204 | — | 11 |
| `DELETE /auth/tokens/{token_id}` | U07 | — | 204 | — | 18 |
| `POST /auth/password` | U05, U41 | — | 200 | — | 627 |
| `POST /users/{user_id}/reset-password` | U36 | 204 | — | — | 286 |
| `GET /ldap-tombstones` | U37 | 200 | 403 | — | 6 |
| `DELETE /ldap-tombstones/{id}` | U37 | 404 | — | — | 8 |
| `GET /ldap-mappings` | U37 | 200 | 403 | — | 7 |
| `POST /ldap-mappings` | U37 | 503 | 403 | — | 5 |
| `GET /ldap-mappings/{id}` | U37 | 404 | 403 | — | 7 |
| `PUT /ldap-mappings/{id}` | U37 | 428 | 403 | — | 7 |
| `DELETE /ldap-mappings/{id}` | U37 | 428 | 403 | — | 6 |
| `POST /ldap-mappings/preview` | U37 | 503 | — | — | 6 |
| `GET /users` | U36 | 200 | 403 | — | 8 |
| `POST /users` | U36 | 201 | — | — | 475 |
| `GET /users/{user_id}` | U36 | 200, 404 | — | — | 11 |
| `PUT /users/{user_id}` | U36 | 200, 409 | 403 | — | 22 |
| `DELETE /users/{user_id}` | U36 | 204 | — | — | 14 |
| `POST /users/{user_id}/unlock` | U36 | 204 | — | — | 10 |
| `DELETE /users/{user_id}/telegram-link` | U36 | 204 | — | — | 9 |
| `DELETE /users/{user_id}/sessions` | U36 | 204 | — | — | 8 |
| `GET /users/{user_id}/tokens` | U36 | 200 | — | — | 8 |
| `DELETE /users/{user_id}/tokens/{token_id}` | U36 | 204 | — | — | 11 |
| `GET /groups` | U37 | 200 | 403 | — | 6 |
| `POST /groups` | U37 | 201 | 403 | — | 19 |
| `GET /groups/{group_id}` | U37 | 200, 404 | 403 | — | 7 |
| `PUT /groups/{group_id}` | U37 | 200, 409 | — | — | 11 |
| `DELETE /groups/{group_id}` | U37 | 204 | — | — | 13 |
| `GET /connections` | U29 | 200 | 403 | — | 7 |
| `POST /connections` | U29 | 201 | 403 | — | 13 |
| `GET /connections/{connection_id}` | U29 | 200, 404 | — | — | 13 |
| `PUT /connections/{connection_id}` | U29 | 200, 409 | — | — | 15 |
| `DELETE /connections/{connection_id}` | U29 | 204 | — | — | 7 |
| `POST /connections/test` | U29 | 200 | — | — | 19 |
| `POST /connections/{connection_id}/test` | U29 | 200 | — | — | 17 |
| `GET /scripts` | U31 | 200 | 403 | — | 9 |
| `POST /scripts` | U31 | 201 | 403 | — | 12 |
| `GET /scripts/{id}` | U31 | 200, 404 | 403 | — | 7 |
| `PUT /scripts/{id}` | U31 | 200, 409 | — | — | 12 |
| `DELETE /scripts/{id}` | U31 | 204 | — | — | 10 |
| `GET /scripts/{id}/versions` | U31 | 200 | — | — | 7 |
| `GET /scripts/{id}/versions/{version}` | U31 | 200 | — | — | 7 |
| `GET /scripts/{id}/diff` | U31 | 200 | — | — | 8 |
| `POST /scripts/{id}/rollback` | U31 | 200 | — | — | 12 |
| `GET /secrets` | U30 | 200 | 403 | — | 11 |
| `POST /secrets` | U30 | 201 | 403 | — | 13 |
| `GET /secrets/{id}` | U30 | 200, 404 | 403 | — | 12 |
| `PUT /secrets/{id}` | U30 | 200, 409 | — | — | 26 |
| `DELETE /secrets/{id}` | U30 | 204 | — | — | 13 |
| `GET /alert-rules` | U35 | 200 | 403 | — | 7 |
| `POST /alert-rules` | U35 | 201 | 403 | — | 16 |
| `GET /alert-rules/{id}` | U35 | 200, 404 | — | — | 10 |
| `PUT /alert-rules/{id}` | U35 | 200, 409 | — | — | 16 |
| `DELETE /alert-rules/{id}` | U35 | 204 | — | — | 13 |
| `GET /recipients` | U33 | 200 | 403 | — | 8 |
| `POST /recipients` | U33 | 201 | 403 | — | 15 |
| `GET /recipients/{id}` | U33 | 200, 404 | 403 | — | 12 |
| `PUT /recipients/{id}` | U33 | 200, 409 | — | — | 28 |
| `DELETE /recipients/{id}` | U33 | 204 | — | — | 22 |
| `GET /chats` | U32 | 200 | 403 | — | 8 |
| `POST /chats` | U32 | 201 | 403 | — | 16 |
| `GET /chats/{id}` | U32 | 200, 404 | 403 | — | 13 |
| `PUT /chats/{id}` | U32 | 200, 409 | — | — | 13 |
| `DELETE /chats/{id}` | U32 | 204 | — | — | 12 |
| `GET /crons` | U34 | 200 | 403 | — | 9 |
| `POST /crons` | U34 | 201 | 403 | — | 19 |
| `GET /crons/{id}` | U34 | 200, 404 | 403 | — | 15 |
| `PUT /crons/{id}` | U34 | 200, 409 | — | — | 14 |
| `DELETE /crons/{id}` | U34 | 204 | — | — | 13 |
| `GET /reports` | U08 | 200 | 200 | — | 11 |
| `POST /reports` | U25 | 201 | 403 | — | 24 |
| `POST /reports/validate` | U21 | 200 | — | — | 13 |
| `GET /reports/{id}` | U08, U41 | 200 | 404 | — | 11 |
| `PUT /reports/{id}` | U25 | 200, 409 | — | — | 22 |
| `DELETE /reports/{id}` | U25 | 204 | — | — | 21 |
| `GET /reports/{id}/links` | U28 | 200 | — | — | 9 |
| `POST /reports/{id}/links` | U28 | 201 | — | — | 20 |
| `DELETE /links/{id}` | U28 | 204 | — | — | 9 |
| `POST /reports/{id}/archive` | U25 | 200 | — | — | 15 |
| `POST /reports/{id}/restore` | U25 | 200 | — | — | 15 |
| `POST /reports/{id}/copy` | U25 | 201 | — | — | 21 |
| `PUT /reports/{id}/access` | U28 | 200 | — | — | 18 |
| `POST /reports/{id}/validate` | U21 | 200 | — | — | 11 |
| `GET /reports/{id}/versions` | U26 | 200 | — | — | 8 |
| `GET /reports/{id}/versions/{version}` | U26 | 200 | — | — | 8 |
| `GET /reports/{id}/dashboards/{node_id}/versions` | U10 | — | 200 | — | 7 |
| `GET /reports/{id}/dashboards/{node_id}/versions/{run_id}` | U10 | — | 200 | — | 9 |
| `POST /reports/{id}/dashboards/{node_id}/live` | U11 | — | 202 | — | 28 |
| `GET /reports/{id}/dashboards/{node_id}/live/{result_id}` | U11 | — | 200 | — | 9 |
| `POST /reports/{id}/dashboards/{node_id}/click` | U12 | — | 200 | — | 7 |
| `GET /reports/{id}/params/{name}/options` | U09 | — | 200 | — | 545 |
| `GET /reports/{id}/view-status` | U44 | — | 202, 200 | — | 21 |
| `GET /reports/{id}/diff` | U26 | 200 | — | — | 9 |
| `POST /reports/{id}/rollback` | U26 | 200 | — | — | 17 |
| `POST /reports/{id}/runs` | U14 | 202 | — | — | 29 |
| `POST /runs/preview` | U24, U43 | 202 | — | — | 20 |
| `GET /system/status` | U38 | 200 | 403 | — | 9 |
| `GET /audit` | U38 | 200 | 403 | — | 9 |
| `GET /runs` | U15 | 200 | 200 | — | 11 |
| `GET /runs/{id}` | U15 | 200 | — | — | 16 |
| `GET /runs/{id}/artifacts/{artifact_id}` | U15 | 200 | — | — | 9 |
| `GET /schema/report` | U19 | 200 | 403 | — | 8 |
| `GET /dictionaries` | U19, U42 | 200 | 403 | — | 10 |
| `GET /components` | U19, U42 | 200 | 403 | — | 7 |
