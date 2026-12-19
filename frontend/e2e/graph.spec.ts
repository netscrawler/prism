import { expect, test, type Page } from '@playwright/test';

const nodes = [
  { id: 'a', component: 'src.http', output: 'orders' },
  { id: 'b', component: 'src.http', output: 'orders' },
  { id: 'sql', component: 'xf.sql', inputs: ['a'] },
  { id: 'end', component: 'xf.sql', inputs: ['sql'] },
];
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
async function open(page: Page, extra = {}, archived = false) {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: 'editor',
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role: 'editor',
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        csrf_token: 'csrf',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
  await page.route('**/api/v1/components', (r) =>
    r.fulfill({
      json: ['src.http', 'xf.sql', 'snk.report'].map((name, i) => ({
        name,
        title: name,
        kind: ['source', 'transform', 'sink'][i],
        inputs: { min: i ? 1 : 0, max: i ? -1 : 0, ordered: false },
        outputs: { count: i === 2 ? 0 : 1, declaration: i === 2 ? 'none' : 'output' },
      })),
    }),
  );
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id: '42',
        version: 1,
        revision: 1,
        archived,
        dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', nodes, ...extra },
      },
    }),
  );
  await page.goto('/reports/42/edit');
  await expect(button(page, 'JSON')).toBeVisible();
  await button(page, 'Схема').click({ timeout: 3000 });
}
test('@F20 независимые таблицы, общий вход, цикл и отмена с клавиатуры', async ({ page }) => {
  await open(page);
  await button(page, 'Выбрать sql').press('Enter');
  await expect(page.getByText(/конфликт/i)).toHaveCount(0);
  const input = page.getByLabel('Добавить вход', { exact: true });
  await input.selectOption('b');
  await expect(page.getByRole('alert')).toContainText(/orders/);
  await expect(page.getByRole('alert')).toContainText('a');
  await expect(page.getByRole('alert')).toContainText('b');
  await input.selectOption('end');
  await expect(page.getByRole('alert')).toContainText(/цикл/i);
  await button(page, 'Удалить вход a').press('Enter');
  await button(page, 'Отменить').press('Enter');
  await expect(button(page, 'Удалить вход a')).toBeVisible();
  await button(page, 'Удалить узел').press('Enter');
  await expect(page.getByRole('dialog')).toContainText('end');
  await button(page, 'Удалить').press('Enter');
  await expect(button(page, 'Выбрать sql')).toHaveCount(0);
  await page.keyboard.press('Control+z');
  await expect(button(page, 'Выбрать sql')).toBeVisible();
  await button(page, 'Повторить').click();
  await expect(button(page, 'Выбрать sql')).toHaveCount(0);
});
test('@F20 панорама и выделение не правят DSL, x-ui ограничен байтами', async ({ page }) => {
  await open(page, { 'x-ui': { note: 'я'.repeat(131060) } });
  await button(page, 'Выбрать a').click();
  const pane = page.locator('.react-flow__pane');
  await pane.dragTo(pane, { sourcePosition: { x: 85, y: 18 }, targetPosition: { x: 157, y: 53 } });
  await expect(button(page, 'Отменить')).toBeDisabled();
  await button(page, 'Свернуть узел').click();
  await expect(page.getByRole('alert')).toContainText('256');
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@F20 порты, перетаскивание и повторное открытие DSL', async ({ page }) => {
  await open(page, {
    nodes: [
      { id: 'a', component: 'src.http' },
      { id: 'sql', component: 'xf.sql', inputs: [] },
    ],
  });
  const a = page.locator('.react-flow__node[data-id="a"]');
  const sql = page.locator('.react-flow__node[data-id="sql"]');
  await expect(a).toBeVisible();
  await a.locator('.source').dragTo(sql.locator('.target'));
  await expect(page.locator('.react-flow__edge')).toHaveCount(1);
  const box = await a.boundingBox();
  if (!box) throw Error('Не виден источник');
  await page.mouse.move(box.x + 22, box.y + 30);
  await page.mouse.down();
  await page.mouse.move(box.x + 65, box.y + 88, { steps: 10 });
  await page.mouse.up();
  await button(page, 'JSON').click();
  const source = page.getByLabel('JSON отчёта');
  await expect(source).toHaveValue(/"x-ui"/);
  const text = await source.inputValue();
  await button(page, 'Отменить').click();
  await expect(source).not.toHaveValue(/"x-ui"/);
  await expect(source).toHaveValue(/"inputs":\s*\[\s*"a"/);
  await source.fill(text);
  await button(page, 'Применить').click();
  await button(page, 'Схема').click();
  const pos = JSON.parse(text)['x-ui'].graph.a;
  await expect(a).toHaveCSS('transform', `matrix(1, 0, 0, 1, ${pos.x}, ${pos.y})`);
  await button(page, 'Свернуть узел').click();
  await button(page, 'JSON').click();
  await button(page, 'Схема').click();
  await expect(button(page, 'Развернуть узел')).toBeVisible();
});

test('@F20 каталог, поиск, переименование и защита буфера', async ({ page }) => {
  await open(page);
  await button(page, 'Добавить').click();
  const search = page.getByLabel('Найти узел или компонент');
  await search.fill('snk');
  await button(page, 'Добавить snk.report').press('Enter');
  await expect(page.getByLabel('ID узла', { exact: true })).toBeFocused();
  await search.press('s');
  await search.press('Control+z');
  await expect(search).toHaveValue('');
  await expect(button(page, 'Отменить')).toBeEnabled();
  await page.getByLabel('Добавить вход', { exact: true }).selectOption('sql');
  await button(page, 'Выбрать sql').click();
  await page.getByLabel('ID узла', { exact: true }).fill('weekly');
  await button(page, 'Переименовать').click();
  await expect(page.getByRole('dialog')).toContainText('end');
  await expect(button(page, 'Отмена')).toBeFocused();
  await page.keyboard.press('Control+z');
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(button(page, 'Переименовать')).toBeFocused();
  await button(page, 'Переименовать').click();
  await page.getByRole('dialog').getByText('Переименовать', { exact: true }).click();
  await expect(button(page, 'Выбрать weekly')).toBeVisible();
  await button(page, 'JSON').click();
  const source = page.getByLabel('JSON отчёта');
  expect(JSON.parse(await source.inputValue()).nodes.at(-1).inputs).toEqual(['weekly']);
  await source.fill('{');
  await button(page, 'Схема').click();
  await expect(button(page, 'Дублировать')).toBeDisabled();
  await button(page, 'JSON').click();
  await expect(source).toHaveValue('{');
});

test('@F20 в архиве доступны просмотр и поиск без изменения графа', async ({ page }) => {
  await open(page, {}, true);
  await button(page, 'Выбрать sql').click();
  await expect(button(page, 'Удалить узел')).toBeDisabled();
  await expect(page.getByLabel('Добавить вход', { exact: true })).toBeDisabled();
  await expect(button(page, 'Отменить')).toHaveCount(0);
});
test('@F20 ошибка каталога, повтор и пустая схема', async ({ page }) => {
  await open(page, { nodes: [] });
  await expect(button(page, 'Выбрать компонент')).toBeVisible();
  let resume!: () => void;
  const wait = new Promise<void>((resolve) => {
    resume = resolve;
  });
  await page.route(
    '**/api/v1/components',
    async (r) => {
      await wait;
      await r.fulfill({ status: 500, json: { error: 'internal_error' } });
    },
    { times: 1 },
  );
  await page.reload();
  await button(page, 'Схема').click();
  await expect(page.getByText('Загружаем каталог компонентов…')).toBeVisible();
  resume();
  await page.getByRole('alert').getByRole('button', { name: 'Повторить' }).click();
  await button(page, 'Выбрать компонент').click();
  await button(page, 'Добавить src.http').click();
  await expect(page.locator('.react-flow__node')).toHaveCount(1);
});
