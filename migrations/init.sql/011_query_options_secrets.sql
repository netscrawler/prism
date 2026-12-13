-- secrets.value is base64(nonce || AES-GCM ciphertext); AAD = name || 0x00 || host
create table secrets (
  name       text primary key,
  value      text not null,
  host       text not null,
  updated_at timestamptz not null default now()
);

alter table queries
  add column options jsonb not null default '{}',
  add column secret  text references secrets(name) on delete restrict;
