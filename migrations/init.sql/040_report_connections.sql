begin;

-- Имя участвует в шифровании и остаётся неизменным при первом сохранении.
alter table connections add constraint connections_report_key
    check (name not like '@report:%' or name = '@report:' || id::text);

create table report_connections (
    connection_id uuid primary key references connections(id) on delete cascade,
    display_name text collate "C" not null check (char_length(display_name) between 1 and 128),
    report_id uuid references reports(id),
    draft_id uuid,
    author_id uuid not null,
    active_at timestamptz not null default now(),
    check (draft_id is not null or report_id is not null)
);

create index report_connections_report on report_connections(report_id);
create index report_connections_draft on report_connections(author_id, draft_id) where draft_id is not null;

-- Права использования подключения проверяются отдельно. Для исполнения сохранённой
-- версии права на отчёт проверены у инициатора, а на подключение — у автора версии.
create function connection_in_scope(uuid, uuid, uuid, uuid, boolean default false)
returns boolean language sql stable as $$
    select exists (
        select from connections c left join report_connections b on b.connection_id=c.id
        where c.id=$1 and (
            c.name not like '@report:%' or (
                b.connection_id is not null and b.report_id is not distinct from $2
                and ($5 or b.report_id is null or (report_permissions(b.report_id,$4) & 5)=5)
                and (b.draft_id is null or (b.draft_id=$3 and b.author_id=$4
                     and b.active_at > now() - interval '24 hours'))
            )
        )
    )
$$;

create function delete_report_connections() returns trigger language plpgsql as $$
begin
    delete from connections where id in (
        select connection_id from report_connections where report_id=old.id
    );
    return old;
end
$$;

create trigger delete_report_connections before delete on reports
for each row execute procedure delete_report_connections();

commit;
