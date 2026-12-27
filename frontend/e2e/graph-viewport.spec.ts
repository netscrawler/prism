import { mockLuaAnalysis } from './lua-fixture';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { button, open } from './graph-fixture';

test.beforeEach(mockLuaAnalysis);

const width = (node: Locator) => node.evaluate((el) => el.getBoundingClientRect().width);

async function zoomOut(page: Page, node: Locator) {
  const initial = await width(node);
  await button(page, 'Уменьшить').click();
  await expect.poll(() => width(node)).toBeLessThan(initial);
}

const nodes = [
  { id: 'data', component: 'src.http' },
  { id: 'xf_sql', component: 'xf.sql', inputs: ['data'] },
  { id: 'xf_lua', component: 'xf.lua' },
];

test('@D06 № 121 перестройка и размер холста сохраняют выбор и ручной масштаб', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await open(page, { nodes });
  const panel = page.getByRole('separator', { name: 'Высота панели данных' });
  await expect(panel).toBeVisible();
  const lua = page.locator('.react-flow__node[data-id="xf_lua"]');
  const sql = page.locator('.react-flow__node[data-id="xf_sql"]');
  await button(page, 'Выбрать xf_lua').click();
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
  await expect(button(page, 'Отменить')).toBeDisabled();
  await zoomOut(page, lua);
  const manual = await width(lua);
  await page.getByLabel('Добавить вход', { exact: true }).selectOption('xf_sql');
  await expect(page.locator('.react-flow__edge')).toHaveCount(2);
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
  await expect(sql).toBeInViewport({ ratio: 0.9999 });
  await expect.poll(() => width(lua)).toBeCloseTo(manual);
  for (let i = 0; i < 6; i++) await panel.press('ArrowUp');
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
  await expect(sql).toBeInViewport({ ratio: 0.9999 });
  await button(page, 'Удалить вход xf_sql').click();
  await expect(page.locator('.react-flow__edge')).toHaveCount(1);
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
  await expect(button(page, 'Узел xf_lua, xf.lua')).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'Отменить').click();
  await expect(button(page, 'Удалить вход xf_sql')).toBeVisible();
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
  await button(page, 'Повторить').click();
  await expect(button(page, 'Удалить вход xf_sql')).toHaveCount(0);
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
});

test('@D06 № 121 видимая связь не сдвигает полотно', async ({ page }) => {
  await open(page, {
    nodes,
    'x-ui': { graph: { xf_lua: { x: 480, y: 0 } } },
  });
  await button(page, 'Вписать граф').click();
  const lua = page.locator('.react-flow__node[data-id="xf_lua"]');
  await lua.click();
  await zoomOut(page, lua);
  const position = await lua.boundingBox();
  await page.getByLabel('Добавить вход', { exact: true }).selectOption('xf_sql');
  await expect(page.locator('.react-flow__edge')).toHaveCount(2);
  expect(await lua.boundingBox()).toEqual(position);
});

test('@D06 № 121 выбор в исторической схеме после изменения размера остаётся только для чтения', async ({
  page,
}) => {
  await open(page, { nodes });
  const version = {
    version: 1,
    author: { id: '17', login: 'irina' },
    comment: '',
    created_at: '2026-12-19T13:15:00Z',
  };
  const path = '**/api/v1/reports/42/versions';
  await page.route(path + '?*', (r) => r.fulfill({ json: { total: 1, items: [version] } }));
  await page.route(path + '/1', (r) =>
    r.fulfill({
      json: { ...version, dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', nodes } },
    }),
  );
  await page.goto('/reports/42/versions/1');
  const lua = button(page, 'Узел xf_lua, xf.lua');
  await lua.click();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(lua).toHaveAttribute('aria-pressed', 'true');
  await expect(lua).toBeInViewport({ ratio: 0.9999 });
  await expect(page.locator('.react-flow__node.draggable')).toHaveCount(0);
  await expect(page.getByLabel('Добавить вход', { exact: true })).toHaveCount(0);
});
