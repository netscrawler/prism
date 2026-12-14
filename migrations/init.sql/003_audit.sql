-- No foreign keys: an audit record must outlive the deleted account or object.
create table audit_events (
  id          bigserial primary key,
  created_at  timestamptz not null default now(),
  actor_id    uuid,
  actor_login text not null,
  actor_ip    inet,
  method      text not null check (method in ('session', 'token', 'bot', 'ctl', 'system')),
  action      text not null,
  object_type text not null,
  object_key  text not null default '',
  result      text not null check (result in ('success', 'denied', 'conflict', 'failed')),
  details     jsonb not null default '{}',
  request_id  text not null default ''
);

create index audit_events_created_at_idx on audit_events (created_at desc, id desc);
create index audit_events_actor_id_idx on audit_events (actor_id);
create index audit_events_object_idx on audit_events (object_type, object_key);
