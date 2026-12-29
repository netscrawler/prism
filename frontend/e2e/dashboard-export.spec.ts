import { expect, test } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const api = '**/api/v1' + path;

test('040.27 перенос файла редактора в другой экземпляр', async ({ page, browser }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: { id, name: 'Заказы', level: 'edit' } }));
  await page.route(api + '/versions?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const raw =
    '{"name":"Заказы","definition":{"schema_version":2,"nodes":[{"id":"orders","component":"src.http","connection":"source","properties":{}}],"panels":[]}}';
  await page.route(api + '/draft', (r) => r.fulfill({ headers: { ETag: '"1"' }, body: raw }));
  await page.goto(path + '?edit=1');
  await page.getByRole('button', { name: 'Версии', exact: true }).click();
  await page.getByRole('button', { name: 'Экспорт JSON' }).press('Enter');
  const pending = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Скачать JSON' }).press('Enter');
  const file = await pending;
  expect(file.suggestedFilename()).toBe('dashboard.json');
  const bytes = await readFile(await file.path());
  expect(bytes.toString()).toBe(raw);

  const target = await browser.newPage();
  await session(target);
  const catalog = '**/api/v1/dashboards';
  await target.route(catalog + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const next = raw.replace('"source"', '"local"');
  await target.route(catalog, (r) => {
    expect(r.request().postData()).toBe(next);
    return r.fulfill({ status: 201, json: { id } });
  });
  await target.route(api, (r) => r.fulfill({ json: { id, name: 'Заказы', level: 'edit' } }));
  await target.route(api + '/draft', (r) => r.fulfill({ headers: { ETag: '"1"' }, body: next }));
  await target.goto('/dashboards');
  await target.getByRole('button', { name: 'Импорт JSON' }).click();
  await target
    .getByLabel('Файл JSON')
    .setInputFiles({ name: file.suggestedFilename(), mimeType: 'application/json', buffer: bytes });
  const field = target.getByLabel('Конфигурация JSON');
  await expect(field).toHaveValue(raw);
  await field.fill(next);
  await target.getByRole('button', { name: 'Создать черновик' }).click();
  await expect(target.getByText('Черновик сохранён')).toBeVisible();
  await target.close();
});

test('040.27 право выгрузки данных не даёт конфигурацию', async ({ page }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: { id, name: 'Заказы', level: 'export' } }));
  const drafts: string[] = [];
  await page.route(api + '/draft', (r) => {
    drafts.push(r.request().url());
    return r.abort();
  });
  await page.goto(path + '?edit=1');
  await expect(page.getByRole('alert').first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Экспорт JSON' })).toHaveCount(0);
  expect(drafts).toEqual([]);
});
