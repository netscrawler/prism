begin;

create table dataset_versions (
    dataset_id uuid not null references datasets(id) on delete cascade,
    version bigint not null check (version > 0),
    name text not null,
    description text not null,
    definition json not null,
    published_at timestamptz not null default clock_timestamp(),
    primary key (dataset_id, version)
);

-- Правка черновика не снимает предупреждение для действующей публикации.
create or replace function dataset_connection_warning(uuid, uuid) returns boolean language sql stable as $$
    select exists (
        select from datasets d
        cross join lateral (
            select d.draft as definition
            union all
            (select v.definition from dataset_versions v where v.dataset_id=d.id order by v.version desc limit 1)
        ) active
        cross join lateral json_array_elements(active.definition->'nodes') node
        cross join lateral (values (coalesce(nullif(node->>'connection',''),
            case when node->>'component' in ('src.jira','src.metabase','src.appmetrica') then 'default' end))) as src(name)
        left join connections c on c.name=src.name
        left join dataset_connections dc on dc.dataset_id=d.id and dc.connection_id=c.id
        where d.id=$1 and d.owner_id=$2
          and exists (select from dataset_connections where dataset_id=d.id)
          and src.name is not null
          and (dc.approved is not true or (
              c.kind='prometheus' and coalesce(c.properties->>'grafana','') <> ''
              and not exists (
                  select from connections g join dataset_connections p on p.connection_id=g.id
                  where g.name=c.properties->>'grafana' and g.kind='grafana' and p.dataset_id=d.id and p.approved
              )
          ))
    )
$$;

commit;
