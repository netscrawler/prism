alter table accounts
  add column telegram_id bigint unique;

create table telegram_link_codes (
  account_id uuid primary key references accounts(id) on delete cascade,
  code_hash  bytea not null unique,
  expires_at timestamptz not null,
  created_at timestamptz not null
);

create table telegram_link_issues (
  account_id uuid not null references accounts(id) on delete cascade,
  issued_at  timestamptz not null
);

create index telegram_link_issues_account_idx on telegram_link_issues (account_id, issued_at);
create index telegram_link_issues_issued_at_idx on telegram_link_issues (issued_at);
