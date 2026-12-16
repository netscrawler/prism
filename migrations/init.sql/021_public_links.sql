begin;

create table public_links (
    id            uuid        primary key,
    -- Keep link tombstones after report deletion.
    report_id     uuid        not null,
    token_hash    bytea       not null unique check (octet_length(token_hash) = 32),
    author_id     uuid,
    author_login  text,
    created_at    timestamptz not null default now(),
    expires_at    timestamptz,
    revoked_at    timestamptz,
    revoke_reason text
);

create index public_links_report_id_created_at on public_links (report_id, created_at desc);
create index public_links_author_id on public_links (author_id) where revoked_at is null;

drop table public_reports;

commit;
