begin;

alter table public_reports
    add column revoked_at timestamptz,
    drop constraint public_reports_report_id_fkey,
    alter column report_id drop not null,
    add foreign key (report_id) references reports (id) on delete set null;

update public_reports p set revoked_at = now(), expires_at = least(p.expires_at, now())
from reports r
where r.id = p.report_id and r.archived;

commit;
