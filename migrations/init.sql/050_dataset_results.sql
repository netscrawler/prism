begin;

create table dataset_results (
    id bigserial primary key,
    dataset_id uuid not null,
    version bigint not null,
    table_name text not null,
    plan_key text not null,
    file_id uuid not null unique,
    checksum bytea not null,
    created_at timestamptz not null default clock_timestamp(),
    foreign key (dataset_id, version) references dataset_versions(dataset_id, version) on delete cascade
);

create index dataset_results_current_idx on dataset_results(plan_key, id desc);
create index dataset_results_version_idx on dataset_results(dataset_id, version);

commit;
