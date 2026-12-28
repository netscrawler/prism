begin;

alter table dataset_results add column last_value jsonb;
alter table dataset_results add column base_id bigint;

-- Две транзакции REPEATABLE READ могут видеть одну базу даже после ожидания блокировки.
-- Для первой порции base_id = 0, для полной замены и кеша — NULL.
create unique index dataset_results_base_idx on dataset_results(plan_key, base_id) where base_id is not null;

commit;
