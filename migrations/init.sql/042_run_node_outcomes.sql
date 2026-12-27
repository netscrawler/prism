alter table run_node_telemetry
    add column failed_format text,
    add column missing_column text;
