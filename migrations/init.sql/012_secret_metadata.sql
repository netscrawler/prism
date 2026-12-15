begin;

alter table secrets add column id uuid;
update secrets set id = md5('secrets:' || name)::uuid;
alter table secrets
    alter column id set not null,
    add unique (id),
    add column revision bigint not null default 1,
    add column updated_by_id uuid,
    add column updated_by_login text not null default 'ctl';

commit;
