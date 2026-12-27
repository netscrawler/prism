import { execFileSync } from 'node:child_process';
import { argon2Sync, randomBytes, randomUUID } from 'node:crypto';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';

// Создаём редактора только после bootstrap первого администратора.
const file = '.prism-dev/demo-password';
if (!existsSync(file)) {
  writeFileSync(file, randomBytes(24).toString('base64url') + '\n', { flag: 'wx', mode: 0o600 });
}
const password = readFileSync(file, 'utf8').trim();
const salt = randomBytes(16);
const key = argon2Sync('argon2id', {
  message: password, nonce: salt, memory: 65536, passes: 3, parallelism: 1, tagLength: 32,
});
const base64 = bytes => bytes.toString('base64').replace(/=+$/, '');
const hash = `$argon2id$v=19$m=65536,t=3,p=1$${base64(salt)}$${base64(key)}`;
const [command, ...args] = process.argv.slice(2);
const account = execFileSync(command, args, { encoding: 'utf8', input: `
  insert into accounts (id, login, display_name, source, role, password_hash)
  values ('00000000-0000-4000-8100-000000000001', 'demo', 'Демо · Отчётность', 'local', 'editor', '${hash}')
  on conflict do nothing;
  select login from accounts where id = '00000000-0000-4000-8100-000000000001'
    and login = 'demo' and source = 'local' and role = 'editor' and not disabled;
` });
if (account.trim() !== 'demo') throw new Error('Логин demo занят или отключён');

// До первого входа демонстрационного редактора в базе ещё нет.
execFileSync(command, args, { input: `
  update reports set owner_id = '00000000-0000-4000-8100-000000000001'
  where id::text like '00000000-0000-4000-8000-00000000000_' and updated_by_login='dev'
    and owner_id is null and revision=1 and everyone_mask=3;
  update script_access a set owner_id = '00000000-0000-4000-8100-000000000001'
  from lua_scripts s where a.script_id=s.id and s.public_id='00000000-0000-4000-8004-000000000001'
    and a.owner_id is null and a.revision=1;
` });

const headers = { Origin: 'http://127.0.0.1:5173', 'Content-Type': 'application/json' };
async function api(path, body, extra) {
  const response = await fetch('http://127.0.0.1:8080/api/v1' + path, {
    method: body ? 'POST' : 'GET', body: JSON.stringify(body), headers: { ...headers, ...extra },
    redirect: 'error', signal: AbortSignal.timeout(10000),
  });
  if (!response.ok) throw new Error(`${path}: HTTP ${response.status} ${await response.text()}`);
  if (response.status === 204) return;
  const data = await response.json();
  if (path === '/auth/login') {
    headers.Cookie = response.headers.get('set-cookie').split(';')[0];
    headers['X-CSRF-Token'] = data.csrf_token;
  }
  return data;
}

await api('/auth/login', { login: 'demo', password });
try {
  for (const line of readFileSync(0, 'utf8').trim().split('\n')) {
    const [id, mode] = line.split('|');
    try {
      const job = await api(`/reports/${id}/runs`, {
        mode, report_revision: 1, confirm: mode === 'manual',
        delivery_version: mode === 'manual'
          ? (await api(`/reports/${id}/delivery-version`)).delivery_version
          : undefined,
      }, { 'Idempotency-Key': randomUUID() });
      const deadline = Date.now() + 60000;
      let run;
      do {
        await sleep(350);
        run = await api('/runs/' + job.run_id);
      } while (['queued', 'running'].includes(run.state) && Date.now() < deadline);
      console.log('Демо:', run.report_title, run.state, run.error_code ?? '', job.run_id);
      if (run.state !== 'succeeded') process.exitCode = 1;
    } catch (error) {
      console.error(id, error.message);
      process.exitCode = 1;
    }
  }
} finally {
  await api('/auth/logout', {});
}
