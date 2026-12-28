begin;

alter table dataset_results add column refresh_failed boolean not null default false;

create table dataset_refresh_ticks (
    dataset_id uuid not null,
    version bigint not null,
    tick timestamptz not null,
    primary key (dataset_id, version),
    foreign key (dataset_id, version) references dataset_versions(dataset_id, version) on delete cascade
);

create or replace function dataset_dependencies(jsonb)
returns table(kind text, consumer_id uuid, dataset_id uuid, version bigint, available boolean)
language sql stable as $$
    with recursive latest as (
        select v.dataset_id, max(v.version) as version
        from dataset_versions v join datasets d on d.id=v.dataset_id
        where not d.archived group by v.dataset_id
    ), roots as (
        select null::text as kind, null::uuid as consumer_id, l.dataset_id, l.version
        from latest l where $1 is null
        union all
        select c.kind, c.consumer_id, c.dataset_id, coalesce(nullif(c.version,0),l.version)
        from dataset_consumers c left join latest l using(dataset_id) where $1 is null
        union all
        select null, null, s.dataset_id, coalesce(s.version,l.version)
        from jsonb_to_recordset($1) as s(dataset_id uuid,version bigint) left join latest l using(dataset_id)
    ), links as (
        select * from roots
        union
        select 'dataset', v.dataset_id, src.id, coalesce(src.version,l.version)
        from links p join dataset_versions v using(dataset_id,version)
        cross join lateral (
            select node->'properties' as props from json_array_elements(v.definition->'nodes') node
            where node->>'component'='src.dataset'
            union all
            select v.definition#>'{materialization,dataset}'
            where v.definition#>>'{materialization,dataset,dataset_id}' is not null
        ) sources
        cross join lateral (values ((props->>'dataset_id')::uuid,
                                    (props->>'version')::bigint)) src(id,version)
        left join latest l on l.dataset_id=src.id
    )
    select p.*, l.dataset_id is not null and v.version is not null
    from links p left join latest l using(dataset_id)
    left join dataset_versions v on v.dataset_id=p.dataset_id and v.version=p.version
$$;

commit;
