begin;

alter table runs drop constraint runs_kind_check,
    add constraint runs_kind_check check (kind in ('cron','manual','test','web','telegram','public','cleanup','preview','view','dataset')),
    add column dataset_id uuid,
    add column dataset_version bigint,
    add column dataset_name text,
    add check (kind <> 'dataset' or (dataset_id is not null and dataset_version is not null and dataset_name is not null and report_id is null));

create table dataset_failures (
    dataset_id uuid not null,
    version bigint not null,
    plan_key text not null,
    started_at timestamptz not null,
    primary key(dataset_id, version, plan_key),
    foreign key(dataset_id, version) references dataset_versions(dataset_id, version) on delete cascade
);

alter table dataset_results add column stale_notified boolean not null default false;

commit;
