begin;

alter table runs drop constraint runs_kind_check;
update runs set kind = 'telegram' where kind = 'lk';
alter table runs add constraint runs_kind_check
    check (kind in ('cron', 'manual', 'test', 'web', 'telegram', 'public', 'cleanup', 'preview', 'view'));

drop index runs_one_active_per_author_report;
create unique index runs_one_active_per_author_report on runs (author_id, report_id)
    where state in ('queued', 'running') and kind in ('web', 'test', 'manual', 'telegram');

commit;
