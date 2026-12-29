begin;

alter table exploration_history
    add column dataset_id uuid,
    add column dataset_version bigint,
    add column run_id uuid,
    add column artifact_id uuid;

alter table exploration_results
    add column dataset_ids uuid[] not null default '{}',
    add column dataset_versions bigint[] not null default '{}',
    add column artifact_ids uuid[] not null default '{}';

-- Локальный SQL наследует все источники сессии, в том числе у производных таблиц.
create function can_read_exploration_tables(
    connection_ids uuid[], dataset_ids uuid[], artifact_ids uuid[],
    actor uuid, cutoff timestamptz, versions bigint[]
)
returns boolean language sql stable as $$
    select can_read_exploration_sources(connection_ids, actor)
        and not exists (
            select from unnest(dataset_ids,versions) as source(id,version)
            where not exists (
                select from datasets d
                join dataset_versions v on v.dataset_id=d.id and v.version=source.version
                where d.id=source.id and not d.archived and dataset_permission(d.id,actor) is not null
                    and not exists (
                        select from (
                            select coalesce(nullif(node->>'connection',''),
                                case when node->>'component' in ('src.jira','src.metabase','src.appmetrica')
                                     then 'default' end) as name, false as storage
                            from json_array_elements(v.definition->'nodes') node
                            union all
                            select nullif(v.definition->>'storage_connection',''), true
                        ) src
                        left join connections c on c.name=src.name
                        left join dataset_connections dc on dc.dataset_id=d.id and dc.connection_id=c.id
                        where src.name is not null and case when src.storage then
                            dc.write_approved is not true or c.kind <> 'postgres'
                            or c.properties->'read_only' is distinct from 'false'::jsonb
                        else dc.approved is not true or (
                            c.kind='prometheus' and coalesce(c.properties->>'grafana','') <> ''
                            and not exists (
                                select from connections g join dataset_connections p on p.connection_id=g.id
                                where g.name=c.properties->>'grafana' and g.kind='grafana'
                                    and p.dataset_id=d.id and p.approved
                            )
                        ) end
                    )
            )
        )
        and not exists (
            select from unnest(artifact_ids) as source(id)
            where not exists (
                select from artifacts a
                join runs j on j.id=a.run_id
                join accounts u on u.id=j.author_id
                left join reports r on r.id=j.report_id
                where a.id=source.id and a.format='prism_table' and a.expires_at>statement_timestamp()
                    and j.author_id=actor and not u.disabled and not u.ad_denied
                    and j.state not in ('queued','running','skipped') and j.kind <> 'view'
                    and (j.finished_at is null or j.finished_at >= cutoff)
                    and journal_run_visible(j.report_id,j.author_id,j.kind,actor,u.role in ('editor','admin'))
                    and ((j.kind='test' and j.report_id is null) or not r.archived)
            )
        )
$$;

commit;
