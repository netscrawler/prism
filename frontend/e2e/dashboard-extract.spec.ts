import { graphCatalog } from './dashboard-graph';
import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const url = '/dashboards/' + id;
const dashboard = '**/api/v1' + url;
const datasets = '**/api/v1/datasets';
const dataset = '00000000-0000-4000-8000-000000000003';
const exact = '9007199254740993';
const graph = [
  {
    id: 'by_day',
    component: 'src.dataset',
    output: 'sales',
    properties: { dataset_id: id, table: 'orders', constants: { customer: Number(exact) } },
  },
];
const panel = {
  id: 'daily',
  layout: { x: 1, y: 0, w: 4, h: 3 },
  source: { scope: 'local', node: 'by_day', table: 'sales' },
  visualization: { kind: 'table' },
  nodes: graph,
};
const draft = {
  name: 'Продажи',
  definition: {
    schema_version: 2,
    items: [{ panel: 'daily' }, { panel: 'other' }],
    panels: [panel, { id: 'other', nodes: graph }],
    variables: [
      { id: 'country', type: 'text', scope: 'panel', target: 'daily', column: 'country' },
    ],
  },
};

for (const outcome of ['успех', 'конфликт набора', 'конфликт дашборда', 'ошибка выхода']) {
  test('Вынос графа — ' + outcome, async ({ page }) => {
    await session(page);
    await graphCatalog(page);
    let raw = JSON.stringify(draft).replaceAll(String(Number(exact)), exact);
    let writes = 0;
    let attempts = 0;
    await page.route(dashboard, (r) =>
      r.fulfill({ json: { id, name: draft.name, level: 'edit' } }),
    );
    await page.route(dashboard + '/draft', (r) => {
      if (r.request().method() === 'GET')
        return r.fulfill({ headers: { ETag: '"7"' }, body: raw, contentType: 'application/json' });
      writes++;
      expect(r.request().headers()['if-match']).toBe('"7"');
      expect(r.request().postData()).toContain(exact);
      expect(r.request().postDataJSON()).toEqual({
        ...draft,
        definition: {
          ...draft.definition,
          panels: [
            {
              ...panel,
              nodes: [
                {
                  id: 'by_day',
                  component: 'src.dataset',
                  output: 'sales',
                  properties: { dataset_id: dataset, table: 'sales', version: 1 },
                },
              ],
            },
            draft.definition.panels[1],
          ],
        },
      });
      if (outcome === 'конфликт дашборда')
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      raw = r.request().postData()!;
      return r.fulfill({ status: 204, headers: { ETag: '"8"' } });
    });
    await page.route(datasets + '?*', (r) =>
      r.fulfill({
        json: { items: [{ id, name: 'Заказы', level: 'edit', published: true }], total: 1 },
      }),
    );
    await page.route(datasets + '/' + id + '/source*', (r) =>
      r.fulfill({
        json: {
          version: 1,
          tables: ['orders'],
          parameters: [{ name: 'customer', type: 'integer', required: true, has_default: false }],
        },
      }),
    );
    await page.route(datasets, (r) => {
      expect(r.request().postData()).toContain(exact);
      expect(r.request().postDataJSON().definition).toEqual({
        schema_version: 2,
        nodes: graph,
        outputs: [
          { node: 'by_day', table: 'sales', columns: [{ name: 'country', type: 'string' }] },
        ],
      });
      return r.fulfill({ status: 201, headers: { ETag: '"1"' }, json: { id: dataset } });
    });
    await page.route(datasets + '/' + dataset + '/publish', (r) => {
      expect(r.request().headers()['if-match']).toBe('"1"');
      if (!attempts++) return r.fulfill({ status: 422, json: { error: 'validation_failed' } });
      if (outcome === 'конфликт набора')
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      return r.fulfill({ json: { version: 1 } });
    });
    await page.route(datasets + '/' + dataset + '/query', (r) => {
      expect(r.request().postDataJSON()).toEqual({ version: 1, table: 'sales' });
      if (outcome === 'ошибка выхода')
        return r.fulfill({ status: 422, json: { error: 'validation_failed' } });
      return r.fulfill({
        json: {
          version: 1,
          table: 'sales',
          columns: [{ name: 'country', type: 'string' }],
          rows: [],
        },
      });
    });
    await page.goto(url + '?edit=1');
    await page.getByRole('button', { name: 'Данные', exact: true }).click();
    await page.getByLabel('Граф данных').selectOption('daily');
    await page.getByText('Вынести в набор данных', { exact: true }).click();
    const form = page.locator('details').filter({ hasText: 'Вынести в набор данных' });
    await form.getByLabel('Колонка 1', { exact: true }).fill('country');
    await form.getByText('Создать набор', { exact: true }).click();
    const publish = form.getByText('Опубликовать набор', { exact: true });
    await publish.click();
    await expect(form.getByRole('alert')).toBeVisible();
    await expect(form.getByRole('link')).toHaveAttribute(
      'href',
      '/datasets/' + dataset + '/access',
    );
    expect(writes).toBe(0);
    const restored = page.waitForResponse((r) => r.url().endsWith(url + '/draft'));
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await restored;
    await publish.click();
    if (outcome !== 'конфликт набора') {
      const replace = form.getByText('Заменить локальный граф', { exact: true });
      await expect(replace).toBeVisible();
      expect(writes).toBe(0);
      await replace.click();
    }
    if (outcome === 'ошибка выхода' || outcome === 'конфликт набора') {
      await expect(form.getByRole('alert')).toBeVisible();
      await form.getByText('Начать заново').click();
      await expect(form.getByText('Создать набор')).toBeVisible();
      expect(writes).toBe(0);
      expect(raw).not.toContain(dataset);
      return;
    }
    if (outcome === 'успех') {
      await expect(form).toHaveCount(0);
      expect(raw).toContain(dataset);
    } else {
      await expect(form.getByText('Перечитать дашборд')).toBeVisible();
      expect(raw).not.toContain(dataset);
    }
    expect(writes).toBe(1);
  });
}
