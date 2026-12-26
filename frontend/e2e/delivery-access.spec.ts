import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';
import { button } from './graph-fixture';
import { accountAction } from './account-menu';
import { contracts, openEditor } from './contracts';

const owner = { view: true, use: true, edit: true };
const empty = { view: false, use: false, edit: false };
const use = { ...empty, use: true, manage: false };
const choice = { id, name: 'Склад', type: 'email', available: true, actions: use };

test('@G12 использование без просмотра в отчёте, правиле и получателе', async ({ page }) => {
  await contracts(page);
  const requested: string[] = [];
  await page.route(/\/api\/v1\/(recipients|crons|chats)(\?|\/)/, (r) => {
    const url = new URL(r.request().url());
    requested.push(url.pathname);
    expect(url.searchParams.get('purpose')).toBe('use');
    const item = url.pathname.endsWith('chats')
      ? { id, title: 'Север', channel: 'tg', active: true, actions: use }
      : url.pathname.endsWith('crons')
        ? { id, name: 'Утро', enabled: true, event_type: 0, actions: use }
        : choice;
    return r.fulfill({ json: { items: [item], total: 1 } });
  });
  await openEditor(page, []);
  await button(page, 'Свойства').click();
  for (const name of [/Склад/, /Утро/]) await page.getByRole('checkbox', { name }).check();
  await expect(page.getByRole('link', { name: /Открыть (получателя|расписание)/ })).toHaveCount(0);
  await session(page, 'admin');
  await page.goto('/recipients/new');
  await page.getByLabel(/^Чат/).selectOption(id);
  await expect(page.getByText(/только для назначения/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Открыть чат' })).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'Тема' })).toHaveCount(0);
  await page.goto('/alert-rules/new');
  await page.getByLabel(/^Получатель/).selectOption(id);
  await expect(page.getByRole('link', { name: 'Открыть получателя' })).toHaveCount(0);
  expect(requested.every((path) => path.split('/').length === 4)).toBe(true);
});

test('@G12 ревизия доступа получателя, отзыв в открытой форме при прежней сессии', async ({
  page,
}) => {
  await session(page, 'admin');
  let denied = false;
  const path = '**/api/v1/recipients/' + id;
  const record = {
    id,
    name: 'Ночная смена',
    type: 'smb',
    remote_path: '/team',
    revision: 1,
    actions: { ...owner, manage: true },
    usages: { reports: [], incomplete: true },
  };
  await page.route(path, (r) =>
    denied
      ? r.fulfill({ status: 404, json: { error: 'not_found' } })
      : r.fulfill({ headers: { ETag: '"card"' }, json: record }),
  );
  let revision = 1;
  await page.route(path + '/access', (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe('"permissions-1"');
      expect(r.request().postDataJSON().everyone).toEqual({ ...empty, use: true });
      revision++;
      return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }
    return r.fulfill({
      headers: { ETag: '"permissions-' + revision + '"' },
      json: {
        owner_id: id,
        owner,
        groups: empty,
        everyone: empty,
        group_ids: [],
        revision,
        available_groups: [],
        available_owners: [{ id, name: 'Анна' }],
      },
    });
  });
  await page.goto('/recipients/' + id);
  await expect(button(page, 'Удалить получателя')).toBeDisabled();
  await button(page, 'Доступ').click();
  for (const theme of ['Светлая', 'Тёмная'] as const) {
    await accountAction(page, theme);
    for (const width of [360, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      await expect(page.getByLabel('Все пользователи · Использовать')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      );
    }
  }
  await page.getByLabel('Все пользователи · Использовать').check();
  const unchanged = page.waitForResponse(path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await unchanged;
  await expect(page.getByLabel('Все пользователи · Использовать')).toBeChecked();
  await button(page, 'Сохранить доступ').click();
  await expect(page.getByText('Сравните изменения доступа')).toBeVisible();
  denied = true;
  const refresh = page.waitForResponse(path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refresh;
  await expect(button(page, 'Повторить загрузку')).toBeVisible();
  await expect(page.locator('main')).not.toContainText(record.name);
  await expect(button(page, 'Доступ')).toHaveCount(0);
  await expect(page.getByText('Сравните изменения доступа')).toHaveCount(0);
});
