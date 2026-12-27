begin;

alter table dashboard_versions add column report_revision bigint;

update dashboard_versions v
set report_revision = r.report_revision
from runs r where r.id = v.run_id and r.report_id = v.report_id;

commit;
