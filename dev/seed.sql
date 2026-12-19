begin;

insert into reports (id, name, active, all_access, updated_by_login, dsl)
select id::uuid, name, true, true, 'dev', format($dsl$
{
  "schema_version": 2, "name": "%1$s", "title": "%2$s", "evaluation": "true",
  "nodes": [
    {"id": "data", "component": "src.http",
     "properties": {"card_uuid": "http://127.0.0.1:18081/%3$s"}},
    {"id": "output", "component": "snk.report", "inputs": ["data"],
     "properties": {
       "title": "%2$s", "formats": ["csv", "html"],
       "layout": {
         "page": {"orientation": "portrait"},
         "rows": [{"blocks": [{"id": "data", "type": "table", "w": 12, "table": "data"}]}]
       }
     }}
  ]
}
$dsl$, name, title, lower(name))::json
from (values
    ('00000000-0000-4000-8000-000000000001', 'Sales', 'Продажи по регионам'),
    ('00000000-0000-4000-8000-000000000002', 'Tickets', 'Обращения по командам')
) as demo(id, name, title);

insert into report_names (name_norm)
select lower(name collate "C") from reports where updated_by_login = 'dev';

insert into report_versions (report_id, version, dsl, author_login)
select id, 1, dsl, updated_by_login from reports where updated_by_login = 'dev';

commit;
