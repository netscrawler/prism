begin;

create table delivery_intents (
    id           uuid        primary key,
    run_id       uuid        not null references runs (id) on delete cascade,
    -- Snapshot identifiers remain available after recipient deletion or artifact expiry.
    recipient_id integer,
    target       jsonb       not null,
    artifact_ids uuid[]      not null,
    state        text        not null default 'pending' check (state in ('pending', 'sent', 'failed', 'unknown')),
    external_ids jsonb,
    error_code   text,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now()
);

create index delivery_intents_run_id on delivery_intents (run_id);

commit;
