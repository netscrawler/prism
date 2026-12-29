begin;

-- Строка означает согласие владельца источника на чтение дашбордом.
create table dashboard_sources (
    dashboard_id  uuid not null references dashboards(id) on delete cascade,
    connection_id uuid references connections(id) on delete cascade,
    dataset_id    uuid references datasets(id) on delete cascade,
    check ((connection_id is null) <> (dataset_id is null)),
    unique (dashboard_id, connection_id),
    unique (dashboard_id, dataset_id)
);

commit;
