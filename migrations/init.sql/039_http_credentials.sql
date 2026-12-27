alter table connections add column http_secret_name text references secrets(name)
    check (http_secret_name is null or kind = 'http');

create index connections_http_secret_idx on connections(http_secret_name)
    where http_secret_name is not null;
