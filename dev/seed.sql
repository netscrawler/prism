begin;

-- Сохраняем форматирование JSON для побайтовой проверки перед запуском.
create temp table demo_reports on commit drop as
select ('00000000-0000-4000-8000-00000000000' || num)::uuid as id, name,
       case when formats::jsonb ? 'html' then 'manual' else 'file' end as mode,
       format($dsl$
{
  "schema_version": 2, "active": true, "name": "%1$s", "title": "%2$s", "evaluation": "true",
  "nodes": [
    {"id": "data", "component": "src.http",
     "properties": {"card_uuid": "http://127.0.0.1:18081/%3$s"}},%4$s
    {"id": "output", "component": "snk.report", "inputs": ["data"%5$s],
     "properties": {
       "title": "%2$s", "formats": %6$s,
       "layout": {
         "page": {"orientation": "portrait"},
         "rows": %7$s
       }
     }}
  ]
}
$dsl$, name, title, lower(name),
  case when summary is not null then format('
    {"id":"summary","component":"xf.sql","inputs":["data"],"properties":{"sql":%s}},', to_json(summary)) end,
  case when summary is not null then ',"summary"' end,
  formats, coalesce(rows, '[{"blocks": [{"id": "data", "type": "table", "w": 12, "table": "data"}]}]')
)::json as dsl
from (values
  (1, 'Sales', 'Продажи по регионам', '["csv", "html"]', null, null),
  (2, 'Tickets', 'Обращения по командам', '["csv", "html"]', null, null),
  (3, 'Orders', 'Заказы за неделю', '["html"]',
   'select sum(paid)::bigint as paid, sum(sent)::bigint as sent, sum(paid - sent)::bigint as backlog from data',
   '[
     {"blocks":[
       {"id":"paid","type":"metric","w":4,"table":"summary","field":"paid","label":"Оплачено","spark":{"table":"data","x":"day","y":"paid"}},
       {"id":"sent","type":"metric","w":4,"table":"summary","field":"sent","label":"Отгружено","spark":{"table":"data","x":"day","y":"sent"}},
       {"id":"pending","type":"metric","w":4,"table":"summary","field":"backlog","label":"Ожидают отгрузки"}
     ]},
     {"blocks":[{"id":"trend","type":"chart","w":12,"table":"data","kind":"line","title":"Заказы по дням","x":"day",
       "series":[{"field":"paid","title":"Оплачено","color":"blue"},{"field":"sent","title":"Отгружено","color":"teal"}]}]},
     {"blocks":[{"id":"daily","type":"table","w":12,"table":"data","columns":[
       {"field":"day","title":"День"},{"field":"paid","title":"Оплачено"},{"field":"sent","title":"Отгружено","bar":{"color":"teal"}}
     ]}]}
   ]'),
  (4, 'Traffic', 'Каналы привлечения', '["html"]',
   'select sum(visits)::bigint as visits, sum(leads)::bigint as leads from data',
   '[
     {"blocks":[
       {"id":"visits","type":"metric","w":6,"table":"summary","field":"visits","label":"Визиты"},
       {"id":"leads","type":"metric","w":6,"table":"summary","field":"leads","label":"Заявки"}
     ]},
     {"blocks":[
       {"id":"sources","type":"chart","w":6,"table":"data","kind":"doughnut","title":"Доля визитов","label":"channel","value":"visits"},
       {"id":"conversion","type":"chart","w":6,"table":"data","kind":"bar","title":"Заявки по каналам","x":"channel",
        "series":[{"field":"leads","title":"Заявки","color":"teal"}],"legend":"none"}
     ]},
     {"blocks":[{"id":"channels","type":"table","w":12,"table":"data","columns":[
       {"field":"channel","title":"Канал"},{"field":"visits","title":"Визиты"},{"field":"leads","title":"Заявки"}
     ]}]}
   ]'),
  (5, 'Stock', 'Остатки на складах', '["xlsx","csv"]', null,
   '[{"blocks":[{"id":"stock","type":"table","table":"data","w":12,"title":"Остатки в штуках",
     "columns":[{"field":"warehouse","title":"Склад"},{"field":"item","title":"Товар"},
                {"field":"qty","title":"В наличии","bar":{"color":"blue"}},{"field":"reserved","title":"Резерв"}],
     "totals":{"qty":"sum","reserved":"sum"}
   }]}]'),
  (6, 'Budget', 'Бюджет отдела за квартал', '["pdf"]', null,
   '[
     {"blocks":[{"id":"title","type":"heading","w":12,"text":"Бюджет отдела за квартал"}]},
     {"blocks":[{"id":"costs","type":"chart","kind":"bar","w":12,"table":"data","title":"Расходы по статьям, ₽","x":"category",
       "series":[{"field":"planned","title":"План","color":"blue"},{"field":"spent","title":"Факт","color":"amber"}]}]},
     {"blocks":[{"id":"details","type":"table","table":"data","w":12,"columns":[
       {"field":"category","title":"Статья расходов"},
       {"field":"planned","title":"План","format":"money","currency":"RUB","decimals":0},
       {"field":"spent","title":"Факт","format":"money","currency":"RUB","decimals":0}
     ],"totals":{"planned":"sum","spent":"sum"}}]}
   ]'),
  (7, 'Funnel', 'Воронка покупок', '["png"]', null,
   '[{"blocks":[{"id":"funnel","type":"chart","kind":"funnel","w":12,"table":"data","height":"l",
     "title":"Покупатели от первого визита до оплаты","label":"stage","value":"users"
   }]}]'),
  (8, 'Shift', 'Итоги дежурства', '["text"]', null,
   '[
     {"blocks":[{"id":"title","type":"heading","w":12,"text":"Итоги ночной смены"}]},
     {"blocks":[{"id":"resolved","type":"metric","w":12,"table":"data","field":"resolved","label":"Устранено инцидентов"}]},
     {"blocks":[{"id":"ongoing","type":"metric","w":12,"table":"data","field":"ongoing","label":"Передано дневной смене"}]},
     {"blocks":[{"id":"note","type":"text","w":12,"text":"До 10:00 проверить очередь платежей после обновления."}]}
   ]')
) as demo(num, name, title, formats, summary, rows);

-- В старом шаблоне не было active. Проверяем оба исходных текста, меняем только рабочий.
update reports r set dsl = d.dsl
from demo_reports d join report_versions v on v.report_id = d.id and v.version = 1
where r.id = d.id and r.name = d.name and r.revision = 1
  and r.active and r.everyone_mask = 3 and not r.archived
  and r.updated_by_login = 'dev' and r.updated_by_id is null
  and v.author_login = 'dev' and v.author_id is null
  and v.dsl::text = replace(d.dsl::text, '"active": true, ', '')
  and r.dsl::text = v.dsl::text
  and not exists (select 1 from report_recipients where report_id = r.id)
  and not exists (select 1 from report_crons where report_id = r.id)
  and not exists (select 1 from report_access_groups where report_id = r.id);

with added as (
    insert into reports (id, name, active, everyone_mask, updated_by_login, dsl)
    select id, name, true, 3, 'dev', dsl from demo_reports d
    where not exists (select 1 from report_names where name_norm = lower(d.name collate "C"))
    on conflict do nothing returning id, name, dsl
), reserved as (
    insert into report_names (name_norm) select lower(name collate "C") from added
)
insert into report_versions (report_id, version, dsl, author_login)
select id, 1, dsl, 'dev' from added;

insert into access_groups (id, name, name_norm, description) values
  ('00000000-0000-4000-8001-000000000001', 'Логистика', 'логистика', 'Отгрузки и складские остатки'),
  ('00000000-0000-4000-8001-000000000002', 'Маркетинг', 'маркетинг', 'Привлечение и воронка покупок')
on conflict do nothing;

insert into crons (public_id, name, cron, description, is_active) values
  ('00000000-0000-4000-8002-000000000001', 'Смена в 09:00', '0 9 * * *', 'Каждое утро после передачи смены', false),
  ('00000000-0000-4000-8002-000000000002', 'Планёрка в понедельник', '30 10 * * 1', 'Обзор прошлой недели в 10:30', false)
on conflict do nothing;

insert into chats (public_id, chat_id, title, type, is_active) values
      ('00000000-0000-4000-8003-000000000001', -1000000000001, 'Склад · Демо', 'supergroup', false),
      ('00000000-0000-4000-8003-000000000002', -1000000000002, 'Дежурная смена · Демо', 'supergroup', false)
on conflict do nothing;

insert into recipients (public_id, name, type, chat_id)
select md5('demo:' || public_id::text)::uuid, title, 'tg', id from chats
where revision = 1 and not is_active and ch_type = 'tg'
  and (public_id, chat_id) in (
    ('00000000-0000-4000-8003-000000000001'::uuid, -1000000000001),
    ('00000000-0000-4000-8003-000000000002'::uuid, -1000000000002)
  )
on conflict do nothing;

with added as (
    insert into lua_scripts (public_id, name, script)
    select '00000000-0000-4000-8004-000000000001', 'AvailableStock.lua',
      $lua$-- Свободный остаток по данным отчёта Stock.
local stock = {}
for i, row in ipairs(inputs.data.records) do
    stock[i] = { item = row.item, warehouse = row.warehouse, available = row.qty - row.reserved }
end
return { stock = stock }$lua$
    where not exists (select 1 from script_names where name_norm = 'availablestock.lua')
    on conflict do nothing returning id, name, script
), reserved as (
    insert into script_access (script_id) select id from added
), named as (
    insert into script_names (name_norm) select lower(name collate "C") from added
)
insert into script_versions (script_id, version, code, author_login)
select id, 1, script, 'dev' from added;

insert into connections (id, name, kind, properties, updated_by_login)
values ('00000000-0000-4000-8005-000000000001', 'DemoHTTP', 'http',
        '{"base_url":"http://127.0.0.1:18081"}', 'dev')
on conflict do nothing;

insert into alert_rules (id, name, enabled, scope_kind, events, recipient_id)
select '00000000-0000-4000-8006-000000000001', 'Дежурство · Сбой и восстановление',
       false, 'all', array['failed', 'recovered'], id
from recipients where public_id = md5('demo:00000000-0000-4000-8003-000000000002')::uuid
on conflict do nothing;

select r.id, d.mode
from reports r join demo_reports d on d.id = r.id and d.name = r.name and d.dsl::text = r.dsl::text
where r.revision = 1 and r.everyone_mask = 3 and r.active and not r.archived and r.updated_by_login = 'dev'
  and not exists (select 1 from report_recipients where report_id = r.id)
  and not exists (select 1 from report_crons where report_id = r.id)
  -- A manual run can also trigger a locally configured alert.
  and (d.mode <> 'manual' or not exists (
      select 1 from alert_rules where enabled and (scope_kind = 'all' or r.id = any(scope_ids)
          or exists (select from report_alert_groups g where g.report_id=r.id and g.group_id=any(scope_ids)))
  ))
  and not exists (select 1 from report_access_groups where report_id = r.id)
  and not exists (
      select 1 from runs where report_id = r.id and (
          state in ('queued', 'running') or (
              state = 'succeeded' and author_id = '00000000-0000-4000-8100-000000000001'
              and kind = case when d.mode = 'manual' then 'manual' else 'web' end
          )
      )
  )
order by r.id;

commit;
