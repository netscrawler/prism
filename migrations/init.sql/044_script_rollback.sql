alter table script_versions
    add column rollback_from int check (rollback_from < version),
    add foreign key (script_id, rollback_from) references script_versions (script_id, version);
