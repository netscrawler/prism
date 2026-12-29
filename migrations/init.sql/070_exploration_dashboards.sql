begin;

-- Исходные и производные снимки сохраняют все публикации сессии даже после удаления дашборда.
alter table exploration_results
    add column dashboards jsonb not null default '[]' check (jsonb_typeof(dashboards) = 'array');

commit;
