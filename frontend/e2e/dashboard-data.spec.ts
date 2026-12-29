import { graphCatalog } from './dashboard-graph';
import { expect, test } from '@playwright/test';
import type { DashboardDraft } from '../src/shared/api';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

test('общий набор, локальный запрос и преобразование с предпросмотром', async ({ page }) => {
  await session(page);
  await graphCatalog(page);
  const path = '/dashboards/' + id;
  const api = '**/api/v1' + path;
  const panels = ['east', 'west', 'total'].map((id) => ({ id }));
  let doc: DashboardDraft = {
    name: 'Продажи',
    definition: { schema_version: 2, panels, items: panels.map(({ id }) => ({ panel: id })) },
  };
  let rev = 1;
  const headers = () => ({ ETag: '"' + rev + '"' });
  await page.route(api, (r) => r.fulfill({ json: { id, name: doc.name, level: 'edit' } }));
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ json: doc, headers: headers() });
    expect(r.request().headers()['if-match']).toBe(headers().ETag);
    doc = r.request().postDataJSON();
    rev++;
    return r.fulfill({ status: 204, headers: headers() });
  });
  await page.route(api + '/preview', (r) =>
    r.fulfill({
      headers: headers(),
      json: {
        panels: {
          total: { visualization: { kind: 'table', columns: ['Всего'], rows: [['241']] } },
        },
      },
    }),
  );
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections: [{ id, name: 'pg', kind: 'postgres' }] } }),
  );
  await page.route('**/api/v1/datasets?*', (r) =>
    r.fulfill({
      json: { items: [{ id, name: 'Заказы', published: true, level: 'use' }], total: 1 },
    }),
  );
  await page.route('**/api/v1/datasets/' + id + '/source', (r) =>
    r.fulfill({ json: { version: 1, tables: ['orders'], parameters: [] } }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const graph = field('Граф данных');
  const source = field('Источник панели');
  const json = field('JSON графа');
  await page.goto(path + '?edit=1');
  await button('Данные').press('Enter');
  await button('Открыть JSON').click();
  await expect(json).toHaveValue('[]');
  await json.fill('[');
  await expect(graph).toBeDisabled();
  await expect(page.getByRole('alert')).toBeVisible();
  await json.fill('[]');
  await button('Набор данных').click();
  await field('Набор').selectOption(id);
  await field('Таблица набора').selectOption('orders');
  for (const panel of ['east', 'west']) {
    await graph.selectOption(panel);
    await source.selectOption({ label: 'Общий · node_1 / node_1' });
  }
  await graph.selectOption('total');
  await button('Запрос PostgreSQL').click();
  await field('Подключение').selectOption('pg');
  await field('Запрос SQL').fill('select 241 as amount');
  await button('Преобразование SQL').click();
  await field('node_1').check();
  await field('Запрос SQL').fill('select sum(amount) as total from node_1');
  await source.selectOption({ label: 'Локальный · node_2 / node_2' });
  await expect(page.getByText('Черновик сохранён')).toBeVisible();
  expect(doc.definition.nodes).toMatchObject([
    { component: 'src.dataset', properties: { dataset_id: id, table: 'orders' } },
  ]);
  expect(doc.definition.panels.map((p) => p.source?.scope)).toEqual(['shared', 'shared', 'local']);
  expect(doc.definition.panels[2]?.nodes).toMatchObject([
    { component: 'src.postgres', connection: 'pg' },
    { component: 'xf.sql', inputs: ['node_1'] },
  ]);
  await page.reload();
  await button('Данные').click();
  await graph.selectOption('east');
  await expect(source.locator('option')).toHaveCount(2);
  await graph.selectOption('total');
  await expect(source.locator('option:checked')).toHaveText('Локальный · node_2 / node_2');
  await button('node_2 · xf.sql').click();
  await button('Открыть JSON').click();
  const original = await json.inputValue();
  await button('Удалить узел').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить узел' }).click();
  expect(JSON.parse(await json.inputValue())).toHaveLength(1);
  await json.fill(original);
  await button('node_2 · xf.sql').click();
  await button('Форматировать JSON').click();
  await expect(page.getByText('Черновик сохранён')).toBeVisible();
  await button('Скрыть JSON').click();
  const step = button('Узел node_2, xf.sql');
  await expect(step).toBeVisible();
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 800 });
      await step.focus();
      await expect(step).toBeFocused();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      );
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({ path: '/tmp/data412' + theme + width + '.png', fullPage: true });
    }
  }
  await button('Предпросмотр').click();
  await expect(page.getByText('241', { exact: true })).toBeVisible();
});
