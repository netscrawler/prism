import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';
import { button } from './graph-fixture';

const owner = { view: true, use: true, edit: true };
const empty = { view: false, use: false, edit: false };
const group = '00000000-0000-4000-8000-000000000003';
const person = '00000000-0000-4000-8000-000000000004';
for (const resource of ['connection', 'secret']) {
  async function setup(page: Page) {
    await session(page);
    const endpoint = '/' + resource + 's';
    const api = '**/api/v1' + endpoint;
    const path = api + '/' + id;
    const record = {
      id,
      name: 'regional',
      revision: 1,
      usages: [],
      actions: { ...owner, manage: true },
      ...(resource === 'connection'
        ? {
            kind: 'grafana',
            source: 'db',
            properties: { url: 'https://demo.test' },
            secrets: { token: true },
          }
        : {
            host: 'demo.test',
            updated_by: { id, login: 'anna' },
            updated_at: '2026-12-10T12:15:00Z',
          }),
    };
    await page.route('**/api/v1/dictionaries', (r) =>
      r.fulfill({
        json: {
          connections: [],
          connection_schemas: {
            grafana: {
              type: 'object',
              properties: {
                url: { type: 'string' },
                token: { type: 'string', 'x-secret': true },
              },
            },
          },
        },
      }),
    );
    return { path, record, api, endpoint };
  }
  async function access(page: Page, path: string, writes: unknown[]) {
    const etag = '"' + resource + '_access:' + id + ':3"';

    await page.route(path + '/access', (r) => {
      if (r.request().method() === 'GET')
        return r.fulfill({
          headers: { ETag: etag },
          json: {
            owner_id: id,
            owner,
            groups: empty,
            everyone: empty,
            group_ids: [],
            revision: 3,
            available_groups: [{ id: group, name: 'Логистика' }],
            available_owners: [
              { id, name: 'anna' },
              { id: person, name: 'Павел' },
            ],
          },
        });
      expect(r.request().headers()['if-match']).toBe(etag);
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 204 });
    });
  }
  test(
    '@G11 ' + resource + ' · после передачи владения сбой чтения не возвращает доступ',
    async ({ page }) => {
      const { path, record, endpoint } = await setup(page);
      const writes: unknown[] = [];
      await access(page, path, writes);
      await page.route(path, (r) =>
        writes.length
          ? r.fulfill({ status: 503, json: { error: 'unavailable' } })
          : r.fulfill({ json: record, headers: { ETag: '"original"' } }),
      );
      await page.goto(endpoint + '/' + id);
      await button(page, 'Доступ').click();
      await page.locator('select[name=owner_id]').selectOption(person);
      await button(page, 'Сохранить доступ').click();
      await page
        .getByRole('dialog')
        .getByRole('button', { name: /Передать/ })
        .click();
      await expect(button(page, 'Повторить загрузку')).toBeVisible();
      await expect(page.locator('main')).not.toContainText(record.name);
      await expect(button(page, 'Доступ')).toHaveCount(0);
    },
  );
  for (const method of resource === 'connection' ? ['PUT', 'DELETE', 'POST'] : ['PUT', 'DELETE']) {
    test(
      '@G11 ' + resource + ' · отказ ' + method + ' и сбой повторного чтения очищают форму',
      async ({ page }) => {
        const { path, record, endpoint } = await setup(page);
        let denied = false;
        await page.route(path + '**', (r) => {
          if (r.request().method() === 'GET')
            return denied
              ? r.fulfill({ status: 503, json: { error: 'unavailable' } })
              : r.fulfill({ json: record, headers: { ETag: '"original"' } });
          expect(r.request().method()).toBe(method);
          denied = true;
          return r.fulfill({ status: 404, json: { error: 'not_found' } });
        });
        await page.goto(endpoint + '/' + id);
        if (resource === 'connection')
          await page.locator('[name="action.token"]').selectOption('replace');
        await page.locator('input[type=password]').fill('issued-before-revoke');
        const refresh = page.waitForResponse(
          (r) => r.status() === 503 && r.url().endsWith(endpoint + '/' + id),
        );
        if (method === 'DELETE') {
          await button(page, 'Удалить').click();
          await page
            .getByRole('dialog')
            .getByRole('button', { name: /Удалить/ })
            .click();
        } else
          await button(
            page,
            method === 'POST'
              ? 'Проверить сохранённое'
              : resource === 'connection'
                ? 'Сохранить'
                : 'Заменить',
          ).click();
        await refresh;
        await expect(button(page, 'Повторить загрузку')).toBeVisible();
        await expect(page.locator('input[type=password]')).toHaveCount(0);
        await expect(page.locator('main')).not.toContainText(record.name);
        await expect(button(page, 'Доступ')).toHaveCount(0);
      },
    );
  }
  test(
    '@G11 ' + resource + ' · мои, выдача использования и отзыв при прежнем профиле',
    async ({ page }) => {
      const { path, record, api, endpoint } = await setup(page);
      await page.route(api + '?*', (r) => {
        const mine = new URL(r.request().url()).searchParams.get('mine');
        return r.fulfill({
          json: mine === 'true' ? { items: [record], total: 1 } : { items: [], total: 0 },
        });
      });
      let denied = false;
      await page.route(path, (r) =>
        denied
          ? r.fulfill({ status: 404, json: { error: 'not_found' } })
          : r.fulfill({ json: record, headers: { ETag: '"original"' } }),
      );
      const writes: unknown[] = [];
      await access(page, path, writes);
      await page.goto(endpoint);
      await page.getByLabel('Владение').selectOption({ label: 'Мои' });
      await page.getByRole('link', { name: record.name, exact: true }).click();
      await button(page, 'Доступ').click();
      await page.getByLabel('Логистика').check();
      await page.getByLabel('Выбранные группы · Использовать').check();
      await page.getByLabel('Все пользователи · Использовать').check();
      await expect(page.getByLabel('Выбранные группы · Просматривать')).not.toBeChecked();
      await button(page, 'Сохранить доступ').click();
      await expect(page.getByText('Доступ сохранён.')).toBeVisible();
      expect(writes).toEqual([
        {
          owner_id: id,
          owner,
          groups: { ...empty, use: true },
          everyone: { ...empty, use: true },
          group_ids: [group],
        },
      ]);
      if (resource === 'connection')
        await page.locator('[name="action.token"]').selectOption('replace');
      await page.locator('input[type=password]').fill('private-input');
      denied = true;
      const refresh = page.waitForResponse(path);
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await refresh;
      await expect(page.locator('input[type=password]')).toHaveCount(0);
      await expect(page.locator('main')).not.toContainText('regional');
      await expect(button(page, 'Доступ')).toHaveCount(0);
      await expect(page.locator('main')).not.toContainText('demo.test');
      await page.route(path, (r) => r.fulfill({ status: 503, json: { error: 'unavailable' } }));
      const retry = page.waitForResponse(path);
      await button(page, 'Повторить загрузку').click();
      await retry;
      await expect(page.locator('main')).not.toContainText('regional');
      await expect(page.locator('input[type=password]')).toHaveCount(0);
      await expect(button(page, 'Доступ')).toHaveCount(0);
    },
  );
}
