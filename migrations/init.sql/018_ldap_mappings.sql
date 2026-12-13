alter table accounts
  add column ad_denied boolean not null default false;

create table ldap_mappings (
  id              uuid primary key,
  ad_group_guid   uuid not null,
  ad_group_dn     text not null,
  kind            text not null,
  role            text,
  access_group_id uuid references access_groups(id) on delete cascade,
  permission      text,
  revision        bigint not null default 1,
  constraint ldap_mappings_target_check check (
    (kind = 'role' and role is not null and access_group_id is null and permission is null)
    or (kind = 'access_group' and role is null and access_group_id is not null and permission is null)
    or (kind = 'permission' and role is null and access_group_id is null and permission is not null)
  )
);

create table ldap_mappings_revision (
  singleton boolean primary key default true check (singleton),
  revision  bigint not null default 1
);

insert into ldap_mappings_revision default values;
