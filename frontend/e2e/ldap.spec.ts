import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const guid = '00000000-0000-4000-8000-000000000003';
const group = { id, name: 'Север', revision: 1, created_at: '2026-01-01T10:00:00Z' };
const api = '**/api/v1/ldap-mappings';
const mapping = {
  id,
  ad_group_guid: guid,
  ad_group_dn: 'CN=North',
  kind: 'role',
  role: 'editor',
  revision: 1,
};

test('@F41 проверка действующих правил не меняет учётку', async ({ page }) => {
  await session(page, 'admin');
  const writes: string[] = [];
  page.on('request', (req) => {
    if (req.method() !== 'GET') writes.push(new URL(req.url()).pathname);
  });
  await page.route('**/api/v1/groups', (r) => r.fulfill({ json: { items: [group] } }));
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [mapping], total: 1 } }));
  let calls = 0;
  await page.route(api + '/preview', (r) => {
    expect(r.request().postDataJSON()).toEqual({ login: 'ivan' });
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    if (calls++)
      return r.fulfill({
        status: 503,
        json: { error: 'ldap_unavailable', request_id: 'offline-41' },
      });
    return r.fulfill({
      json: {
        ad_groups: [{ guid, dn: 'CN=Finance' }],
        role: 'editor',
        groups: [id],
        permissions: ['manage_delivery', 'publish_reports'],
      },
    });
  });
  await page.goto('/ldap-mappings');
  const login = page.getByLabel('Логин AD');
  await expect(login).toBeVisible({ timeout: 2500 });
  await login.fill('ivan');
  await login.press('Enter');
  await expect(page.getByText('CN=Finance', { exact: false })).toBeVisible();
  const result = page.getByRole('region', { name: 'Результат проверки' });
  for (const value of ['Редактор', 'Север', 'доставк', 'публикаци'])
    await expect(result).toContainText(new RegExp(value, 'i'));
  await login.press('Enter');
  await expect(page.getByRole('alert')).toContainText(/AD.*недоступен|AD.*отключён/);
  await expect(result).toHaveCount(0);
  expect(writes).toEqual(Array(2).fill('/api/v1/ldap-mappings/preview'));
  expect(page.url()).not.toContain('ivan');
});

test('@F41 снятие запрета не восстанавливает прежнюю учётку', async ({ page }) => {
  await session(page, 'admin');
  const writes: string[] = [];
  await page.route('**/api/v1/ldap-tombstones?*', (r) => {
    const items = writes.length
      ? []
      : [{ id, object_guid: guid, login: 'ivan', deleted_at: group.created_at, deleted_by: null }];
    return r.fulfill({ json: { items, total: items.length } });
  });
  page.on('request', (req) => {
    if (req.method() !== 'GET') writes.push(req.method() + ' ' + new URL(req.url()).pathname);
  });
  await page.route('**/api/v1/ldap-tombstones/' + id, (r) => {
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    return r.fulfill({ status: 204 });
  });
  await page.goto('/ldap-tombstones');
  const remove = page.getByRole('button', { name: /Снять запрет/ });
  await expect(remove).toBeVisible({ timeout: 2500 });
  await remove.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(guid);
  await expect(dialog).toContainText(/ID/);
  await expect(dialog.getByText('Отмена')).toBeFocused();
  await page.keyboard.press('Escape');
  expect(writes).toEqual([]);
  await remove.click();
  await dialog.getByText('Снять запрет', { exact: true }).click();
  await expect(page.getByText('ivan', { exact: true })).toHaveCount(0);
  await expect(page.getByText(/Запретов нет/)).toBeVisible();
  expect(writes).toEqual(['DELETE /api/v1/ldap-tombstones/' + id]);
});

for (const role of ['editor', 'viewer']) {
  test('@F41 недоступно для ' + role, async ({ page }) => {
    await session(page, role);
    const reads: string[] = [];
    page.on('request', (req) => {
      if (req.url().includes('/api/v1/ldap-')) reads.push(req.url());
    });
    await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    for (const path of [
      '/ldap-mappings',
      '/ldap-mappings/new',
      '/ldap-mappings/' + id,
      '/ldap-tombstones',
    ]) {
      await page.goto(path);
      await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
      await expect(page.getByRole('link', { name: /Сопоставления AD|Запреты входа/ })).toHaveCount(
        0,
      );
    }
    expect(reads).toEqual([]);
  });
}

test('@F41 возврат к строке, переименование и удаление группы доступа', async ({ page }) => {
  await session(page, 'admin');
  let name = 'Север';
  const rule = { ...mapping, kind: 'access_group', role: undefined, access_group_id: id };
  await page.route('**/api/v1/groups', (r) =>
    r.fulfill({ json: { items: name ? [{ ...group, name }] : [] } }),
  );
  await page.route(api + '?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    const second = params.get('offset') === '50';
    const items = second ? (name ? [rule] : []) : [{ ...mapping, ad_group_dn: 'CN=First' }];
    return r.fulfill({ json: { items, total: name ? 51 : 50 } });
  });
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ json: rule, headers: { ETag: '"original"' } }),
  );
  await page.goto('/ldap-mappings');
  await page.getByRole('button', { name: 'Далее' }).click();
  const row = page.getByRole('link', { name: rule.ad_group_dn });
  await expect(page.getByRole('table')).toContainText(name);
  const create = page.getByRole('link', { name: 'Создать сопоставление' });
  await create.click();
  await page.getByRole('button', { name: 'Сопоставления AD' }).click();
  await expect(create).toBeFocused();
  await expect(row).toBeVisible();
  await row.click();
  await expect(page.getByLabel(/Назначение/)).toHaveValue(id);
  name = 'Восток';
  await page.getByRole('button', { name: 'Сопоставления AD' }).click();
  await expect(row).toBeFocused();
  await expect(page.getByRole('table')).toContainText(name);
  name = '';
  await page.getByRole('button', { name: 'Обновить' }).click();
  await expect(page.getByText('CN=First')).toBeVisible();
  await expect(row).toHaveCount(0);
});

test('@F41 снятие последнего запрета страницы после ошибки и повтора', async ({ page }) => {
  await session(page, 'admin');
  let removed = false;
  const item = {
    id,
    object_guid: guid,
    login: 'ivan',
    deleted_at: group.created_at,
    deleted_by: guid,
  };
  await page.route('**/api/v1/ldap-tombstones?*', (r) => {
    const second = new URL(r.request().url()).searchParams.get('offset') === '50';
    const items = second ? (removed ? [] : [item]) : [{ ...item, login: 'anna-first' }];
    return r.fulfill({ json: { items, total: removed ? 50 : 51 } });
  });
  await page.route('**/api/v1/ldap-tombstones/' + id, (r) => {
    removed = true;
    return r.fulfill({ status: 204 });
  });
  await page.route(
    '**/api/v1/ldap-tombstones?*',
    (r) => r.fulfill({ status: 500, json: { error: 'internal', request_id: 'list-error' } }),
    { times: 1 },
  );
  await page.goto('/ldap-tombstones');
  await expect(page.getByRole('alert')).toContainText('list-error');
  await page.getByRole('button', { name: 'Обновить' }).click();
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(page.getByRole('table')).toContainText('ivan');
  await page.getByText('Снять запрет').click();
  await page.getByRole('dialog').getByText('Снять запрет', { exact: true }).click();
  await expect(page.getByRole('table')).toContainText('anna-first');
});

test('@F41 поздняя проверка не видна после потери прав', async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/groups', (r) => r.fulfill({ json: { items: [] } }));
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [mapping], total: 1 } }));
  let pending: import('@playwright/test').Route | undefined;
  await page.route(api + '/preview', (r) => {
    pending = r;
  });
  await page.goto('/ldap-mappings');
  const login = page.getByLabel('Логин AD');
  await login.fill('ivan');
  await login.press('Enter');
  await expect.poll(() => !!pending).toBe(true);
  await session(page, 'viewer');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await pending!.fulfill({
    json: { ad_groups: [{ guid, dn: 'CN=Hidden' }], groups: [], permissions: [], role: 'admin' },
  });
  await expect(page.getByText(/CN=Hidden|CN=North|Сопоставления AD/)).toHaveCount(0);
});

test('@F41 недоступные имена групп не скрывают назначения и код запроса', async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/groups', (r) =>
    r.fulfill({
      status: 429,
      headers: { 'Retry-After': '18' },
      json: { error: 'rate_limited', request_id: 'groups-41' },
    }),
  );
  await page.route(api + '?*', (r) =>
    r.fulfill({
      json: { items: [{ ...mapping, kind: 'access_group', access_group_id: id }], total: 1 },
    }),
  );
  await page.goto('/ldap-mappings');
  await expect(page.getByRole('alert')).toContainText('groups-41');
  await expect(page.getByRole('alert')).toContainText('18 с.');
  await expect(page.getByRole('table')).toContainText(id);
});
