begin;

alter table integration_settings drop constraint integration_settings_channel_check;
alter table integration_settings add check (channel in ('smtp','smb','telegram','max'));

-- Только личные отправки, уже принятые к моменту автоматической отвязки.
create table telegram_queued_deliveries (
    run_id uuid primary key references runs(id) on delete cascade
);

commit;
