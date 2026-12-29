begin;

create table dashboard_links (
    id uuid primary key,
    dashboard_id uuid not null,
    version bigint not null,
    token_hash bytea not null unique,
    password_hash text,
    expires_at timestamptz,
    policy json not null,
    foreign key (dashboard_id, version) references dashboard_publications(dashboard_id, version) on delete cascade
);
create index dashboard_links_dashboard on dashboard_links(dashboard_id,version);

create view active_dashboard_links as
select l.* from dashboard_links l join dashboards d on d.id=l.dashboard_id
where not d.archived and (l.expires_at is null or l.expires_at>clock_timestamp())
    and l.version=(select max(p.version) from dashboard_publications p where p.dashboard_id=l.dashboard_id);

commit;
