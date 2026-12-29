begin;

create table dashboard_publications (
    dashboard_id uuid not null references dashboards(id) on delete cascade,
    version bigint not null check (version > 0),
    name text not null,
    description text not null,
    definition json not null,
    dataset_ids uuid[] not null,
    -- Сохраняем идентификатор автора и после удаления учётной записи.
    author_id uuid not null,
    published_at timestamptz not null default clock_timestamp(),
    primary key (dashboard_id, version)
);

alter function dashboard_permission(uuid, uuid) rename to dashboard_grant_level;
create or replace function dashboard_permission(uuid, uuid) returns text language sql stable as $$
    select level from dashboard_grant_level($1,$2) as g(level)
    where level in ('edit','publish','manage')
       or exists (select from dashboard_publications where dashboard_id=$1)
$$;

commit;
