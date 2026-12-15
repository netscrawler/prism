begin;

create table report_names (
    name_norm  text collate "C" primary key,
    created_at timestamptz not null default now()
);

create table report_versions (
    report_id    uuid not null references reports (id) on delete cascade,
    version      int not null check (version >= 1),
    dsl          json not null,
    author_id    uuid,
    author_login text not null,
    created_at   timestamptz not null default now(),
    comment      text,
    primary key (report_id, version)
);

-- The C collation matches case folding for ASCII report names, regardless of database locale.
insert into report_names (name_norm)
select lower(name collate "C") from reports;

insert into report_versions (report_id, version, dsl, author_id, author_login, created_at)
select id, 1, dsl, updated_by_id, updated_by_login, updated_at
from reports;

-- JSON extraction decodes every string, including x-ui. Keep the stored DSL intact.
create function report_dsl_for_queries(document json) returns json
language sql immutable strict as $$
    select case when strpos(document::text, $needle$\u0000$needle$) > 0
        then regexp_replace(document::text, $pattern$(\\\\)|\\u0000$pattern$, $replacement$\1$replacement$, 'g')::json
        else document
    end
$$;

commit;
