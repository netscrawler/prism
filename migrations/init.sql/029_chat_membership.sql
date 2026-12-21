-- Existing permissions stay intact until the bot verifies its membership.
alter table chats
    add column membership text not null default 'unknown' check (membership in ('unknown', 'member', 'left')),
    add column event_time_ms bigint not null default 0,
    add column event_id bigint not null default 0,
    add column event_membership text not null default 'unknown',
    add column membership_epoch bigint not null default 0;
