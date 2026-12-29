import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';
import { ownerRights, readerRights } from './report-rights';

const api = '**/api/v1/dashboards';
const path = '/dashboards/' + id + '?edit=1';

async function catalog(page: Page, role = 'editor') {
  await session(page, role);
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(api + '/' + id, (r) => r.fulfill({ json: { id, level: 'edit' } }));
  await page.route(api + '/' + id + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { name: 'Продажи', definition: { schema_version: 2, panels: [] } },
    }),
  );
  await page.goto('/dashboards');
  await expect(page.getByText('Нет доступных дашбордов.')).toBeVisible();
}

test('040.27 зритель не получает команды создания', async ({ page }) => {
  await catalog(page, 'viewer');
  await expect(page.getByRole('button', { name: /Из отчёта|Импорт JSON/ })).toHaveCount(0);
});

test('040.27 преобразование отчёта только после подтверждения', async ({ page }) => {
  await catalog(page);
  const report = {
    id: '42',
    name: 'sales',
    title: 'Продажи',
    active: true,
    archived: false,
    updated_at: '2026-12-29T00:00:00Z',
    ...ownerRights,
  };
  const src = {
    id: 'data',
    component: 'src.postgres',
    connection: 'sales',
    properties: { query: 'select 1' },
  };
  const output = {
    id: 'out',
    component: 'snk.report',
    inputs: ['data'],
    properties: {
      title: 'Продажи',
      formats: ['html'],
      layout: {
        page: { orientation: 'portrait' },
        rows: [{ blocks: [{ id: 'sales', type: 'table', table: 'data', w: 12 }] }],
      },
    },
  };
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({ json: { items: [report, { ...report, id: '43', ...readerRights }], total: 2 } }),
  );
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        ...report,
        version: 1,
        revision: 1,
        dsl: {
          schema_version: 2,
          evaluation: 'true',
          active: true,
          name: report.name,
          title: report.title,
          nodes: [src, output],
        },
      },
    }),
  );
  const writes: unknown[] = [];
  await page.route(api, (r) => {
    writes.push(r.request().postDataJSON());
    return r.fulfill({ status: 201, json: { id } });
  });
  const open = page.getByRole('button', { name: 'Из отчёта' });
  for (const action of ['Отмена', 'Создать черновик']) {
    await open.press('Enter');
    const select = page.getByRole('combobox', { name: 'Отчёт', exact: true });
    await select.selectOption('42');
    await expect(select.locator('option[value="43"]')).toHaveCount(0);
    await page.getByRole('button', { name: 'Преобразовать' }).click();
    await expect(page.getByLabel('Конфигурация JSON')).toBeVisible();
    expect(writes).toHaveLength(0);
    await page.getByRole('button', { name: action }).click();
    if (action === 'Отмена') await expect(open).toBeFocused();
  }
  await expect(page).toHaveURL(path);
  expect(writes).toEqual([
    expect.objectContaining({
      definition: expect.objectContaining({
        nodes: [src],
        panels: [
          expect.objectContaining({ source: { scope: 'shared', node: 'data', table: 'data' } }),
        ],
      }),
    }),
  ]);
});

test('040.27 исправление файла и смена источника после отказа', async ({ page }) => {
  await catalog(page);
  const requests: string[] = [];
  await page.route(api, (r) => {
    requests.push(r.request().postData()!);
    return requests.length === 1
      ? r.fulfill({ status: 422, json: { error: 'validation_failed' } })
      : r.fulfill({ status: 201, json: { id } });
  });
  await page.getByRole('button', { name: 'Импорт JSON' }).click();
  await page.getByLabel('Файл JSON').setInputFiles({
    name: 'dashboard.json',
    mimeType: 'application/json',
    buffer: Buffer.from('{'),
  });
  const field = page.getByLabel('Конфигурация JSON');
  const submit = page.getByRole('button', { name: 'Создать черновик' });
  await submit.click();
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(field).toBeFocused();
  expect(requests).toHaveLength(0);
  const raw =
    '{"name":"Продажи","definition":{"schema_version":2,"panels":[],"nodes":[{"id":"data","component":"src.postgres","connection":"old","properties":{"query":"select 1"}}]}}';
  await field.fill(raw);
  await submit.click();
  await expect(page.getByRole('alert')).toContainText('Проверьте введённые данные');
  await expect(field).toHaveValue(raw);
  const corrected = raw.replace('old', 'new');
  await field.fill(corrected);
  await submit.click();
  await expect(page).toHaveURL(path);
  expect(requests).toEqual([raw, corrected]);
});

for (const code of ['csrf_failed', 'forbidden']) {
  test(
    '040.27 сохраняет правки после возврата и ждёт ручной повтор при ' + code,
    async ({ page }) => {
      await catalog(page);
      const raw = '{"name":"Новая сводка","definition":{"schema_version":2,"panels":[]}}';
      const writes: string[] = [];
      await page.route(api, (r) => {
        writes.push(r.request().postData()!);
        return writes.length === 1
          ? r.fulfill({ status: 403, json: { error: code } })
          : r.fulfill({ status: 201, json: { id } });
      });
      await page.getByRole('button', { name: 'Импорт JSON' }).click();
      await page.getByLabel('Файл JSON').setInputFiles({
        name: 'dashboard.json',
        mimeType: 'application/json',
        buffer: Buffer.from('{}'),
      });
      const dialog = page.getByRole('dialog', { name: 'Импорт JSON' });
      const field = dialog.getByLabel('Конфигурация JSON');
      await field.fill(raw);
      const checked = page.waitForResponse('**/api/v1/auth/me');
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await checked;
      await expect(field).toHaveValue(raw);
      const submit = dialog.getByRole('button', { name: 'Создать черновик' });
      await submit.click();
      await expect(dialog.getByRole('alert')).toContainText(
        code === 'csrf_failed' ? 'Обновите профиль' : 'Недостаточно прав',
      );
      await expect(field).toHaveValue(raw);
      expect(writes).toEqual([raw]);
      await submit.click();
      await expect(page).toHaveURL(path);
      expect(writes).toEqual([raw, raw]);
    },
  );
}
