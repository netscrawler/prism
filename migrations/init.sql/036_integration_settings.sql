-- Реквизиты SMTP и SMB содержат только зашифрованные пароли.
create table integration_settings (
    channel text primary key check (channel in ('smtp', 'smb')),
    revision bigint not null default 1 check (revision > 0),
    active jsonb not null,
    pending jsonb,
    error_code text not null default '' check (error_code in ('', 'check_failed', 'key_unavailable'))
);
