begin;

alter table lua_scripts add column revision bigint not null default 1;
alter table lua_scripts add column public_id uuid;
update lua_scripts set public_id = md5('lua_scripts:' || id::text)::uuid;
alter table lua_scripts alter column public_id set not null, add unique (public_id);

create table script_names (
    name_norm  text collate "C" primary key,
    created_at timestamptz not null default now()
);

create table script_versions (
    script_id    int not null references lua_scripts (id) on delete cascade,
    version      int not null check (version >= 1),
    code         text not null,
    author_id    uuid,
    author_login text not null,
    created_at   timestamptz not null default now(),
    comment      text,
    primary key (script_id, version)
);

-- Only ASCII names are valid for new scripts. Kelvin sign and long s fold to ASCII too.
insert into script_names (name_norm)
select lower(translate(name, U&'\212A\017F', 'ks') collate "C") from lua_scripts;

insert into script_versions (script_id, version, code, author_login)
select id, 1, script, 'ctl' from lua_scripts;

commit;
