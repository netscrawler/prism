begin;

alter table datasets add column archived boolean not null default false;

-- После архивации только удаление проверяет исходную роль.
alter function dataset_permission(uuid, uuid) rename to dataset_role;
create or replace function dataset_permission(uuid, uuid) returns text language sql stable as $$
    select dataset_role($1,$2) from datasets where id=$1 and not archived
$$;

-- Нулевая версия означает последнюю публикацию.
create table dataset_consumers (
    kind text not null check (kind in ('report','dashboard')),
    consumer_id uuid not null,
    dataset_id uuid not null references datasets(id),
    version bigint not null check (version >= 0),
    primary key (kind, consumer_id, dataset_id, version)
);

-- NULL выбирает все активные корни, иначе проверяем только предлагаемые ссылки.
create function dataset_dependencies(jsonb)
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
        cross join lateral json_array_elements(v.definition->'nodes') node
        cross join lateral (values ((node->'properties'->>'dataset_id')::uuid,
                                    (node->'properties'->>'version')::bigint)) src(id,version)
        left join latest l on l.dataset_id=src.id
        where node->>'component'='src.dataset'
    )
    select p.*, l.dataset_id is not null and v.version is not null
    from links p left join latest l using(dataset_id)
    left join dataset_versions v on v.dataset_id=p.dataset_id and v.version=p.version
$$;

commit;
