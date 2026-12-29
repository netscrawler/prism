import { expect, test } from '@playwright/test';
import { session, id } from './lua-fixture';
import { contracts } from './contracts';
import { button, open } from './graph-fixture';
import type { DatasetDraft } from '../src/shared/api';
const api = '**/api/v1/datasets';
const item = { id, name: 'Продажи', published: true, level: 'use', description: '' };
const params = [
  { name: 'area', type: 'string' },
  { name: 'count', type: 'integer' },
];
const properties = {
  dataset_id: id,
  table: 'Итоги  2026',
  version: 2,
  references: { region: 'area' },
  constants: { limit: 17 },
};
const node = { id: 'src_dataset', component: 'src.dataset', properties };
test.beforeEach(async ({ page }) => {
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [item], total: 1 } }));
  await page.route(api + '/' + id + '/source*', (r) => {
    const v = new URL(r.request().url()).searchParams.get('version');
    if (v === '4') return r.fulfill({ status: 404, json: { error: 'not_found' } });
    return r.fulfill({
      json: {
        version: Number(v) || 3,
        tables: ['Итоги  2026', 'total'],
        parameters: [
          { name: 'region', type: 'string', required: true, has_default: false },
          { name: 'limit', type: 'integer', required: true, has_default: false },
          { name: 'date', type: 'date', required: true, has_default: true },
        ],
      },
    });
  });
});

test('Отчёт открывает закреплённый источник и меняет привязки', async ({ page }) => {
  await open(page, { nodes: [node], parameters: params });
  await button(page, 'Выбрать src_dataset').click();
  await expect(page.getByLabel('Таблица набора')).toHaveValue('Итоги  2026');
  await expect(page.getByLabel('Привязка region')).toHaveValue('ref:area');
  await expect(page.getByLabel('Константа limit')).toHaveValue('17');
  await expect(page.getByLabel('Привязка date')).toHaveValue('');
  await page.getByLabel('Привязка limit').selectOption('ref:count');
  await expect(page.getByLabel('Константа limit')).toHaveCount(0);
  await page.getByLabel('Номер публикации').fill('4');
  await expect(page.getByText('Не удалось загрузить публикацию.', { exact: false })).toBeVisible();
  await page.getByLabel('Версия набора').selectOption('latest');
  await expect(page.getByLabel('Таблица набора')).toHaveValue('Итоги  2026');
  await expect(page.getByLabel('Привязка limit')).toHaveValue('ref:count');
});

test('Набор сохраняет источник с use, старый ответ не заменяет выбранную версию', async ({
  page,
}) => {
  await session(page);
  await contracts(page);
  const target = '00000000-0000-4000-8000-000000000003';
  let draft: DatasetDraft = {
    name: 'Итоги',
    definition: { schema_version: 2, nodes: [], outputs: [], parameters: params },
  };
  const path = api + '/' + target;
  await page.route(path, (r) =>
    r.fulfill({ json: { ...item, id: target, name: draft.name, published: false, level: 'edit' } }),
  );
  await page.route(path + '/draft', (r) => {
    const headers = { ETag: '"dataset:' + target + ':1"' };
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: draft });
    draft = r.request().postDataJSON();
    return r.fulfill({ status: 204, headers });
  });
  await page.goto('/datasets/' + target + '/edit');
  await button(page, 'Выбрать компонент').click();
  await button(page, 'Добавить src.dataset').click();
  await page.locator('[name="/properties/dataset_id"]').selectOption(id);
  await expect(page.getByLabel('Версия набора')).toContainText('Последняя · 3');
  await page.getByLabel('Версия набора').selectOption('fixed');
  await expect(page.getByLabel('Номер публикации')).toHaveValue('3');
  const stale = page.waitForRequest('**/source?version=1');
  let release: () => void;
  const wait = new Promise<void>((r) => (release = r));
  await page.route('**/source?version=1', async (r) => {
    await wait;
    await r.fulfill({ json: { version: 1, tables: ['old'], parameters: [] } });
  });
  await page.getByLabel('Номер публикации').fill('1');
  await stale;
  await page.getByLabel('Номер публикации').fill('2');
  await page.getByLabel('Таблица набора').selectOption('Итоги  2026');
  release!();
  await page.getByLabel('Привязка region').selectOption('ref:area');
  await page.getByLabel('Привязка limit').selectOption('constant');
  await page.getByLabel('Константа limit').fill('17');
  await button(page, 'Сохранить черновик').click();
  await expect.poll(() => draft.definition.nodes).toEqual([node]);
  await page.reload();
  await button(page, 'Выбрать src_dataset').click();
  await expect(page.getByLabel('Константа limit')).toHaveValue('17');
});
