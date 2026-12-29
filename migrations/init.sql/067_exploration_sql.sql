begin;

alter table exploration_history
    add column sql_text text not null default '',
    add column params jsonb;

alter table exploration_results rename column source_id to source_ids;
alter table exploration_results alter column source_ids type uuid[] using array[source_ids];

create function can_read_exploration_sources(uuid[], uuid)
returns boolean language sql stable as $$
    select not exists (
        select from unnest($1) as source(id)
        where (source_permissions(source.id, $2) & 2) = 0
    )
$$;

commit;
