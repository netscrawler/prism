create table dataset_connections (
    dataset_id uuid not null references datasets(id) on delete cascade,
    connection_id uuid not null references source_access(id),
    approved boolean not null,
    primary key (dataset_id, connection_id)
);

create index dataset_connections_source on dataset_connections(connection_id);

-- source_access сохраняет UUID после удаления. Потеря источника остаётся видна
-- владельцу, пока тот не уберёт зависимость из графа.
create function dataset_connection_warning(uuid, uuid) returns boolean language sql stable as $$
    select exists (
        select from datasets d
        cross join lateral json_array_elements(d.draft->'nodes') node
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
