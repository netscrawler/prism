begin;

alter table dataset_results add column size_bytes bigint not null default 0 check (size_bytes >= 0);

-- Очистка истории и каскадное удаление публикации возвращают место одинаково.
create function release_dataset_storage() returns trigger language plpgsql as $$
begin
    update storage_usage set used_bytes = used_bytes - old.size_bytes where id = 1;
    return old;
end
$$;

create trigger release_dataset_storage after delete on dataset_results
    for each row when (old.size_bytes > 0) execute procedure release_dataset_storage();

commit;
