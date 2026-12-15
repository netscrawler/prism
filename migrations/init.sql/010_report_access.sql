alter table reports add column all_access boolean not null default false;

create table report_access_groups (
    report_id uuid not null references reports(id) on delete cascade,
    group_id  uuid not null references access_groups(id) on delete cascade,
    primary key (report_id, group_id)
);

create index report_access_groups_group_idx on report_access_groups (group_id);

create function report_visible_to(
    report_uuid uuid, is_active boolean, is_archived boolean, all_access boolean, account_uuid uuid
) returns boolean
language sql stable
as $$
    select is_active and not is_archived and (
        all_access or exists (
            select 1
            from report_access_groups rg
            join account_groups ag using (group_id)
            where rg.report_id = report_uuid and ag.account_id = account_uuid
        )
    );
$$;
