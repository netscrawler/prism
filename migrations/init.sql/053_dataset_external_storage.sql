begin;

alter table dataset_connections add column write_approved boolean not null default false;

-- Правка черновика не снимает предупреждение для действующей публикации.
create or replace function dataset_connection_warning(uuid, uuid) returns boolean language sql stable as $$
    select exists (
        select from datasets d
        cross join lateral (
            select d.draft as definition
            union all
            (select v.definition from dataset_versions v where v.dataset_id=d.id order by v.version desc limit 1)
        ) active
        cross join lateral (
            select coalesce(nullif(node->>'connection',''),
                case when node->>'component' in ('src.jira','src.metabase','src.appmetrica') then 'default' end), false
            from json_array_elements(active.definition->'nodes') node
            union all
            select active.definition->>'storage_connection', true
        ) as src(name, storage)
        left join connections c on c.name=src.name
        left join dataset_connections dc on dc.dataset_id=d.id and dc.connection_id=c.id
        where d.id=$1 and d.owner_id=$2
          and exists (select from dataset_connections where dataset_id=d.id)
          and src.name is not null
          and case when src.storage then
              dc.write_approved is not true or c.kind <> 'postgres'
              or c.properties->'read_only' is distinct from 'false'::jsonb
          else dc.approved is not true or (
              c.kind='prometheus' and coalesce(c.properties->>'grafana','') <> ''
              and not exists (
                  select from connections g join dataset_connections p on p.connection_id=g.id
                  where g.name=c.properties->>'grafana' and g.kind='grafana' and p.dataset_id=d.id and p.approved
              )
          ) end
    )
$$;

commit;
