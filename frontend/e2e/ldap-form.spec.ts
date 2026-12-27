import { accountLink } from './account-menu';
import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const api = '**/api/v1/ldap-mappings';
const guid = '00000000-0000-4000-8000-000000000033';
const access = '00000000-0000-4000-8000-000000000034';
const path = '/ldap-mappings/' + id;
const rule = {
  id,
  ad_group_guid: guid,
  ad_group_dn: 'CN=Support',
  revision: 1,
  kind: 'role',
  role: 'viewer',
};
const headers = { ETag: '"ldap_mapping:' + id + ':1"' };
const updated = { ETag: '"ldap_mapping:' + id + ':2"' };

test.beforeEach(async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/system/status', (r) =>
    r.fulfill({ json: { ldap: { configured: true } } }),
  );
  await page.route('**/api/v1/groups', (r) =>
    r.fulfill({
      json: {
        items: [{ id: access, name: 'Поддержка', revision: 2, created_at: '2026-01-02T10:00:00Z' }],
      },
    }),
  );
});

for (const [target, body] of [
  ['editor', { kind: 'role', role: 'editor' }],
  [access, { kind: 'access_group', access_group_id: access }],
  ['publish_reports', { kind: 'permission', permission: 'publish_reports' }],
] as const) {
  test('@F41 создание, замена цели и удаление ' + target, async ({ page }) => {
    let current: object = {};
    let writes = 0;
    await page.route(api, (r) => {
      expect(r.request().postDataJSON()).toEqual({ ad_group_guid: guid, ...body });
      current = { id, ad_group_guid: guid, ad_group_dn: rule.ad_group_dn, revision: 1, ...body };
      return r.fulfill({ status: 201, headers, json: current });
    });
    await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    await page.route(api + '/' + id, (r) => {
      const req = r.request();
      if (req.method() !== 'GET') {
        expect(req.headers()['x-csrf-token']).toBe('csrf');
        expect(req.headers()['if-match']).toBe(writes ? updated.ETag : headers.ETag);
        writes++;
        if (req.method() === 'DELETE') return r.fulfill({ status: 204 });
        expect(req.postDataJSON()).toEqual({
          ad_group_guid: guid,
          kind: 'permission',
          permission: 'manage_delivery',
        });
        current = { ...req.postDataJSON(), revision: 2, id, ad_group_dn: rule.ad_group_dn };
      }
      return r.fulfill({ headers: writes ? updated : headers, json: current });
    });
    await page.goto('/ldap-mappings/new');
    await page.getByLabel('GUID группы AD').fill(guid);
    const select = page.getByLabel('Назначение');
    await select.selectOption(target);
    await page.getByRole('button', { name: 'Создать сопоставление' }).click();
    await expect(page).toHaveURL(path);
    await expect(select).toHaveValue(target);
    await select.selectOption('manage_delivery');
    await page.getByRole('button', { name: 'Сопоставления AD' }).click();
    await page.getByRole('dialog').getByText('Остаться').click();
    await expect(select).toHaveValue('manage_delivery');
    await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect(page.getByText('Ревизия 2')).toBeVisible();
    await page.getByRole('button', { name: 'Удалить сопоставление' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByText('Отмена')).toBeFocused();
    await expect(dialog).toContainText(guid);
    await dialog.getByRole('button', { name: 'Удалить сопоставление' }).click();
    await expect(page).toHaveURL('/ldap-mappings');
    expect(writes).toBe(2);
  });
}
for (const status of [409, 428]) {
  test('@F41 ручной перенос без автозаписи при ' + status, async ({ page }) => {
    let writes = 0;
    await page.route(api + '/' + id, (r) => {
      if (r.request().method() === 'PUT') {
        writes++;
        expect(r.request().headers()['if-match']).toBe(writes === 1 ? headers.ETag : updated.ETag);
        if (writes === 1)
          return r.fulfill({
            status,
            json: { error: status === 409 ? 'version_conflict' : 'if_match_required' },
          });
      }
      return r.fulfill({
        headers: writes ? updated : headers,
        json: writes ? { ...rule, revision: 2, role: writes === 1 ? 'admin' : 'editor' } : rule,
      });
    });
    await page.goto(path);
    const select = page.getByLabel('Назначение');
    await select.selectOption('editor');
    const save = page.getByRole('button', { name: 'Сохранить', exact: true });
    await save.click();
    await page.getByText('Перенести изменения').click();
    await expect(select).toHaveValue('editor');
    expect(writes).toBe(1);
    await save.click();
    await expect(page.getByText('Изменения сохранены.')).toBeVisible();
    expect(writes).toBe(2);
  });
}
test('@F41 ошибка поля и сверка списка при потере ответа создания', async ({ page }) => {
  let posts = 0;
  await page.route(api, (r) => {
    if (++posts === 1)
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ field: 'ad_group_guid', code: 'invalid', message: 'Проверьте GUID' }],
        },
      });
    return r.abort();
  });
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [rule], total: 1 } }));
  await page.goto('/ldap-mappings/new');
  const field = page.getByLabel('GUID группы AD');
  await field.fill(access);
  await page.getByLabel('Назначение').selectOption('viewer');
  const save = page.getByRole('button', { name: 'Создать сопоставление' });
  await save.click();
  await expect(field).toHaveAccessibleDescription('Проверьте GUID группы AD.');
  await field.fill(guid);
  await save.click();
  await expect(page.getByRole('link', { name: id })).toHaveAttribute('href', path);
  await expect(field).toHaveValue(guid);
  await expect(save).toBeDisabled();
  await page.getByText('Разрешить повторное создание').click();
  await expect(save).toBeEnabled();
  expect(posts).toBe(2);
});

for (const status of [409, 428, 0]) {
  test(
    '@F41 сверка перед повторным удалением после ' + (status || 'потери ответа'),
    async ({ page }) => {
      const tags: string[] = [];
      await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
      await page.route(api + '/' + id, (r) => {
        if (r.request().method() === 'GET')
          return r.fulfill({
            headers: tags.length ? updated : headers,
            json: tags.length ? { ...rule, revision: 2, role: 'admin' } : rule,
          });
        expect(r.request().method()).toBe('DELETE');
        tags.push(r.request().headers()['if-match'] ?? '');
        if (tags.length > 1) return r.fulfill({ status: 204 });
        if (!status) return r.abort();
        return r.fulfill({
          status,
          json: { error: status === 409 ? 'version_conflict' : 'if_match_required' },
        });
      });
      await page.goto(path);
      const remove = page.getByRole('button', { name: 'Удалить сопоставление', exact: true });
      const confirm = page
        .getByRole('dialog')
        .getByRole('button', { name: 'Удалить сопоставление' });
      await remove.click();
      await confirm.click();
      const accept = page.getByText('Принять версию сервера');
      await expect(accept).toBeVisible();
      await expect(page.locator('dd').filter({ hasText: 'Зритель' })).toBeVisible();
      await expect(page.locator('dd').filter({ hasText: 'Администратор' })).toBeVisible();
      await expect(remove).toBeDisabled();
      await expect(page.getByText('Отменить правки')).toHaveCount(0);
      await accept.click();
      expect(tags).toEqual([headers.ETag]);
      await remove.click();
      await confirm.click();
      await expect(page).toHaveURL('/ldap-mappings');
      expect(tags).toEqual([headers.ETag, updated.ETag]);
    },
  );
}

test('@F41 после 403 администратор повторяет чтение карточки вручную', async ({ page }) => {
  let gets = 0;
  await page.route(api + '/' + id, (r) =>
    ++gets === 1
      ? r.fulfill({ status: 403, json: { error: 'forbidden' } })
      : r.fulfill({ json: rule, headers }),
  );
  await page.goto(path);
  await page.getByText('Повторить загрузку', { exact: true }).click();
  await expect(page.getByLabel('Назначение')).toHaveValue('viewer');
  expect(gets).toBe(2);
});

test('@F41 неизвестные группы AD и Prism указаны по-русски у своих полей', async ({ page }) => {
  await page.route(api, (r) =>
    r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: [
          { field: 'ad_group_guid', code: 'unknown', message: 'AD group was not found' },
          { field: 'access_group_id', code: 'unknown', message: 'access group was not found' },
        ],
      },
    }),
  );
  await page.goto('/ldap-mappings/new');
  const field = page.getByLabel('GUID группы AD');
  await field.fill(guid);
  const select = page.getByLabel('Назначение');
  await select.selectOption(access);
  await page.getByRole('button', { name: 'Создать сопоставление' }).click();
  await expect(field).toHaveAccessibleDescription('Группа AD не найдена.');
  await expect(select).toHaveAccessibleDescription('Группа доступа не найдена.');
});

for (const conflict of [false, true]) {
  test(
    '@F41 возврат фокуса прерывает сверку после ' + (conflict ? '409' : 'PUT'),
    async ({ page }) => {
      let puts = 0;
      let interrupted = false;
      const fresh = { ...rule, revision: 2, role: conflict ? 'admin' : 'editor' };
      await page.route(api + '/' + id, async (r) => {
        if (r.request().method() === 'PUT') {
          puts++;
          if (conflict) return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
        } else if (!puts) return r.fulfill({ headers, json: rule });
        else if (!interrupted) {
          interrupted = true;
          await page.evaluate(() => window.dispatchEvent(new Event('focus')));
          return r.abort();
        }
        return r.fulfill({ headers: updated, json: fresh });
      });
      await page.goto(path);
      const select = page.getByLabel('Назначение');
      await select.selectOption('editor');
      await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
      await expect(page.getByText('Ревизия 2')).toBeVisible();
      if (conflict) await page.getByText('Перенести изменения').click();
      await expect(select).toHaveValue('editor');
      await expect(select).toBeEnabled();
      expect(interrupted).toBe(true);
      expect(puts).toBe(1);
    },
  );
}

for (const lost of [false, true]) {
  test(
    '@F41 проверка прав после ухода до ' + (lost ? 'обрыва DELETE' : 'ответа DELETE'),
    async ({ page }) => {
      let pending: import('@playwright/test').Route | undefined;
      await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
      await page.route(api + '?*', (r) => r.fulfill({ json: { items: [rule], total: 1 } }));
      await page.route(api + '/' + id, (r) => {
        if (r.request().method() === 'GET') return r.fulfill({ json: rule, headers });
        pending = r;
      });
      await page.goto('/ldap-mappings');
      const row = page.getByRole('link', { name: rule.ad_group_dn });
      await row.click();
      await page.getByRole('button', { name: 'Удалить сопоставление' }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Удалить сопоставление' }).click();
      await expect.poll(() => !!pending).toBe(true);
      await page.goBack();
      await expect(row).toBeVisible();
      let stale: import('@playwright/test').Route | undefined;
      if (!lost) {
        await page.route(
          '**/api/v1/auth/me',
          (r) => {
            stale = r;
          },
          { times: 1 },
        );
        await page.evaluate(() => window.dispatchEvent(new Event('focus')));
        await expect.poll(() => !!stale).toBe(true);
      }
      await session(page, 'viewer');
      if (lost) await pending!.abort();
      else await pending!.fulfill({ status: 204 });
      await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
      await stale?.fallback();
      await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
      await expect(row).toHaveCount(0);
    },
  );
}

test('@F41 повторно открытая карточка обновляется после позднего PUT', async ({ page }) => {
  let pending: import('@playwright/test').Route | undefined;
  let saved = false;
  const fresh = { ...rule, revision: 2, role: 'editor' };
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [rule], total: 1 } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill(saved ? { headers: updated, json: fresh } : { headers, json: rule });
    pending = r;
  });
  await page.goto('/ldap-mappings');
  const row = page.getByRole('link', { name: rule.ad_group_dn });
  await row.click();
  const select = page.getByLabel('Назначение');
  await select.selectOption('editor');
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect.poll(() => !!pending).toBe(true);
  await accountLink(page, 'Сопоставления AD');
  await page.getByRole('dialog').getByRole('button', { name: 'Уйти без сохранения' }).click();
  await row.click();
  await expect(select).toHaveValue('viewer');
  saved = true;
  await pending!.fulfill({ headers: updated, json: fresh });
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(select).toHaveValue('editor');
});

test('@A04 отключение AD при записи сохраняет правки и блокирует пробу', async ({ page }) => {
  let writes = 0;
  let initial: import('@playwright/test').Route | undefined;
  await page.route('**/api/v1/system/status', (r) => {
    if (!initial) {
      initial = r;
      return;
    }
    return r.fulfill({ json: { ldap: { configured: false } } });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: rule });
    writes++;
    return r.fulfill({ status: 503, json: { error: 'ldap_unavailable' } });
  });
  await page.goto(path);
  const login = page.getByLabel('Логин AD');
  await expect.poll(() => !!initial).toBe(true);
  const select = page.getByLabel('Назначение');
  await select.selectOption('editor');
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText(/Настройте подключение к AD/)).toBeVisible();
  await initial!.fulfill({ json: { ldap: { configured: true } } });
  await expect(login).toBeDisabled();
  await expect(select).toHaveValue('editor');
  expect(writes).toBe(1);
});
