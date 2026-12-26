import { ownerRights } from './report-rights';
import { expect, test, type Page } from '@playwright/test';
import { contracts, openEditor } from './contracts';

const button = (page: Page, name: string | RegExp) =>
  page.getByRole('button', { name, exact: true });
const action = (page: Page) => page.getByRole('combobox', { name: 'Действие', exact: true });
async function open(page: Page) {
  await contracts(page);
  await openEditor(
    page,
    [
      {
        id: 'source',
        component: 'src.http',
        properties: { card_uuid: 'https://example.test/data' },
      },
      {
        id: 'sales',
        component: 'xf.lua',
        inputs: ['source'],
        properties: {
          script_name: 'daily',
          outputs: [{ name: 'sales', columns: [{ name: 'sum', type: 'integer' }] }],
        },
      },
      {
        id: 'output',
        component: 'snk.report',
        inputs: ['sales', 'source'],
        properties: {
          title: 'Итоги',
          formats: ['html'],
          layout: {
            page: { orientation: 'portrait' },
            rows: [
              {
                blocks: [
                  { id: 'table', type: 'table', w: 6, table: 'sales' },
                  {
                    id: 'chart',
                    type: 'chart',
                    w: 6,
                    table: 'source',
                    kind: 'pie',
                    label: 'region',
                    value: 'total',
                  },
                ],
              },
            ],
          },
        },
      },
    ],
    false,
    {
      parameters: [
        { name: 'region', type: 'string' },
        { name: 'amount', type: 'number' },
      ],
    },
  );
  await button(page, 'Макет').click();
}
async function actions(page: Page) {
  await button(page, 'JSON').click();
  const value = JSON.parse(await page.getByLabel('JSON отчёта').inputValue());
  return value.nodes
    .at(-1)
    .properties.layout.rows[0].blocks.map((b: { on_click?: object }) => b.on_click);
}

test('@F25 фильтр учитывает типы, переход хранит имя отчёта и пары параметров', async ({
  page,
}) => {
  const full = {
    archived: false,
    active: true,
    all: false,
    groups: [],
    ...ownerRights,
    updated_at: '2026-01-01T00:00:00Z',
  };
  await page.route(/\/api\/v1\/reports\?/, (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          { ...full, id: '42', name: 'Sales', title: 'Продажи' },
          { ...full, id: '43', name: 'Detail', title: 'Детали' },
        ],
      },
    }),
  );
  await page.route('**/api/v1/reports/43', (r) =>
    r.fulfill({
      json: {
        id: '43',
        revision: 1,
        active: false,
        archived: false,
        ...ownerRights,
        dsl: {
          name: 'Detail',
          title: 'Детали',
          nodes: [],
          parameters: [
            { name: 'zone', type: 'string' },
            { name: 'cost', type: 'number' },
          ],
        },
      },
    }),
  );
  await open(page);
  await button(page, /^Блок table ·/).click();
  await action(page).selectOption('filter');
  await page.getByLabel('Параметр фильтра').selectOption('region');
  await page.getByLabel('Поле фильтра').fill('sum');
  const error = page.getByRole('alert').filter({ hasText: /integer.*string/ });
  await expect(error).toBeVisible();
  await page.getByLabel('Параметр фильтра').selectOption('amount');
  await expect(error).toHaveCount(0);
  await button(page, /^Блок chart ·/).click();
  await action(page).selectOption('open_report');
  const target = page.getByLabel('Целевой отчёт');
  await target.selectOption('Detail');
  await expect(target.locator('option[value=Sales]')).toHaveCount(0);
  await page.getByLabel('Поле для zone').fill('region');
  await page.getByLabel('Поле для cost').fill('total');
  expect(await actions(page)).toEqual([
    { action: 'filter', param: 'amount', field: 'sum' },
    { action: 'open_report', report: 'Detail', params: { zone: 'region', cost: 'total' } },
  ]);
});
test('@F25 URL не исполняется, удаление требует подтверждения', async ({ page }) => {
  await open(page);
  await button(page, /^Блок chart ·/).click();
  await action(page).selectOption('url');
  const url = page.getByLabel('Адрес ссылки', { exact: true });
  await url.fill('javascript:alert(1)');
  await expect(page.getByRole('alert').filter({ hasText: /HTTP или HTTPS/ })).toBeVisible();
  const template = 'https://example.org/?q=${row.region}';
  await url.fill(template);
  await action(page).selectOption('');
  await button(page, 'Отмена').click();
  await expect(url).toHaveValue(template);
  await action(page).selectOption('');
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить' }).click();
  await button(page, 'Отменить').click();
  await expect(url).toHaveValue(template);
  await button(page, 'Повторить').click();
  expect(await actions(page)).toEqual([undefined, undefined]);
});
