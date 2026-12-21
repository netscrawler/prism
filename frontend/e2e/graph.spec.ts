import { contracts, openEditor } from './contracts';
import { expect, test, type Page } from '@playwright/test';
import { button, open } from './graph-fixture';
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
  await expect(button(page, 'Добавить')).toBeDisabled();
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
  await page.reload();
  await expect(button(page, 'Добавить параметр')).toBeVisible();
  await page.route(
    '**/api/v1/components',
    async (r) => {
      await wait;
      await r.fulfill({ status: 500, json: { error: 'internal_error' } });
    },
    { times: 1 },
  );
  await button(page, 'Схема').click();
  await expect(page.getByText('Загружаем каталог компонентов…')).toBeVisible();
  resume();
  await page.getByRole('alert').getByRole('button', { name: 'Повторить' }).click();
  await button(page, 'Выбрать компонент').click();
  await button(page, 'Добавить api').click();
  await expect(page.locator('.react-flow__node')).toHaveCount(1);
});

test('@R01 выбранный узел сохраняется после повторного чтения', async ({ page }) => {
  await open(page);
  const selected = button(page, 'Выбрать sql');
  await selected.click();
  const read = page.waitForResponse('**/api/v1/reports/42');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await read;
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Отменить')).toBeDisabled();
});

async function picker(
  page: Page,
  connections: { name: string; kind: string }[],
  nodes: unknown[] = [],
) {
  await contracts(page);
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections, secrets: [], http_secrets: {} } }),
  );
  await openEditor(page, nodes);
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
}

test('@R03 поиск по имени и добавление выбранного PostgreSQL за один шаг', async ({ page }) => {
  await picker(page, [
    { name: 'Заказы', kind: 'postgres' },
    { name: 'Продажи', kind: 'postgres' },
  ]);
  const group = page.locator('details').filter({ hasText: 'Подключения' });
  await expect(group.locator('summary')).toHaveText('Подключения2');
  await expect(group.getByRole('button')).toHaveText(['Заказы', 'Продажи']);
  const search = page.getByLabel('Найти узел или компонент');
  await search.fill('postgres');
  await expect(page.getByRole('button', { name: /^Добавить / })).toHaveCount(0);
  await search.fill('прод');
  await expect(group.getByRole('button')).toHaveText(['Продажи']);
  await button(page, 'Добавить Продажи').press('Enter');
  await expect(page.getByLabel('ID узла', { exact: true })).toBeFocused();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('Продажи');
  await button(page, 'Отменить').click();
  await expect(button(page, 'Выбрать компонент')).toBeVisible();
  await button(page, 'Повторить').click();
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes).toEqual([
    { id: 'src_postgres', component: 'src.postgres', connection: 'Продажи', properties: {} },
  ]);
});

test('@R03 различает одноимённые подключения разных видов', async ({ page }) => {
  await picker(page, [
    { name: 'main', kind: 'postgres' },
    { name: 'main', kind: 'grafana' },
    { name: 'main · grafana', kind: 'postgres' },
  ]);
  await expect(button(page, 'Добавить main · grafana · postgres')).toBeVisible();
  await expect(button(page, 'Добавить main · postgres')).toBeVisible();
  await button(page, 'Добавить main · grafana').click();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('main');
  await expect(button(page, 'Выбрать src_grafana_alerts')).toBeVisible();
});

test('@R03 пустой список, прежняя ссылка и прямой URL', async ({ page }) => {
  const prior = { id: 'old', component: 'src.postgres', connection: 'gone' };
  await picker(page, [], [prior]);
  await expect(page.getByText('Нет доступных подключений')).toBeVisible();
  await expect(page.getByRole('button', { name: /^Добавить src\./ })).toHaveCount(0);
  for (const name of ['xf.sql', 'qa.assert', 'snk.report'])
    await expect(button(page, 'Добавить ' + name)).toBeVisible();
  await button(page, 'К узлам').click();
  await button(page, 'Выбрать old').click();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('gone');
  await expect(page.getByText(/неподходящий вид/)).toBeVisible();
  await button(page, 'Добавить').click();
  await button(page, 'Указать прямой URL').click();
  await page.getByLabel('Прямой URL', { exact: true }).fill('https://example.test/items');
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes).toEqual([
    prior,
    {
      id: 'src_http',
      component: 'src.http',
      properties: { card_uuid: 'https://example.test/items' },
    },
  ]);
});
