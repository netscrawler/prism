# Design

## Context

- Хранение отчётов v2 (`reports.dsl`, `active`, `archived`, `revision`) — S2.2; `auth.Visible` и `store.GetVisible` — L1.6; группы — L2.1.
- Предпосылки: архивированы ЛК-1…ЛК-3 и SYS-1…SYS-3. Перед apply сверить с кодом (`/opsx:update`).

## Decisions

### D1. Доступ
`reports.all_access bool default false`, `report_access_groups(report_id, group_id)` с каскадом. Предикат видимости для viewer — один SQL-фрагмент `active and not archived and (all_access or exists(select 1 from report_access_groups g join account_groups a using(group_id) where g.report_id = r.id and a.account_id = $viewer))`, используется и в списке, и в `GetVisible`, и позже в запусках и дашбордах.

### D2. Проекции
Два DTO: `ReportFull` и `ReportViewer`. Выбор по роли в обработчике; viewer-проекция строится из DSL (параметры через `params.Decl` без `options_from.node`/`pattern`, выходы — узлы `snk.report`). Ответы не сериализуют строки БД напрямую (LK-LIFE-09).

### D3. Статус последнего запуска
Подзапрос к журналу запусков (`report_runs` текущего вида; после L7.1 — к новому журналу) только для editor/admin.

## Risks / Trade-offs

- [Предикат видимости в нескольких местах] → один SQL-фрагмент в запросах sqlc и один Go-помощник; тест A08 на списке и на единичном GET.
