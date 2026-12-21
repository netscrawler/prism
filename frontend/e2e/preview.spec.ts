import { expect, test } from '@playwright/test';
import { button, mock, open } from './graph-fixture';
test('@F26 выборка, устаревание и срок', async ({ page }) => {
  await page.clock.install();
  const requests = await mock(page, {
    tables: [
      { name: '_params', columns: [], row_count: 0, rows: [] },
      {
        name: 'orders',
        columns: [{ name: 'order_no', type: 'string' }],
        row_count: 150,
        rows: Array.from({ length: 100 }, (_, i) => [i === 0 ? null : i === 1 ? '' : 'N' + i]),
      },
    ],
  });
  await open(page, { uses_period: false });
  await button(page, 'Предпросмотр узла').click({ timeout: 3000 });
  await expect(page.getByText(/100 из 150/)).toBeVisible();
  await expect(page.getByRole('cell')).toHaveCount(100);
  await expect(page.getByText('_params')).toHaveCount(0);
  await expect(page.getByRole('cell').first()).toHaveText('null');
  await expect(page.getByRole('cell').nth(1)).toHaveText('""');
  await button(page, 'Выбрать sql').click();
  await expect(page.getByText(/устарел/)).toBeVisible();
  await page.clock.fastForward(3601000);
  await expect(page.getByText(/Срок.*истёк/)).toBeVisible();
  await expect(page.getByRole('cell')).toHaveCount(0);
  expect(requests).toEqual([expect.stringMatching(/runs\/preview$/)]);
});

test('@F26 ручной параметр, повтор исходного снимка и правка до ответа', async ({ page }) => {
  const requests = await mock(page, { tables: [] });
  const sent: { body: string | null; key: string }[] = [];
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/runs/preview', async (route) => {
    const r = route.request();
    sent.push({ body: r.postData(), key: r.headers()['idempotency-key']! });
    if (sent.length === 1) return route.abort();
    await wait;
    await route.fallback();
  });
  await open(page, {
    default_period: 'yesterday',
    parameters: [
      {
        name: 'price',
        title: 'Цена',
        required: true,
        type: 'integer',
        options_from: { node: 'external', field: 'n' },
      },
    ],
  });
  const start = button(page, 'Предпросмотр узла');
  await expect(start).toBeDisabled();
  await button(page, 'Параметры').click();
  await page.getByLabel('Цена').fill('9007199254740993');
  await start.click();
  await button(page, 'Повторить отправку').click();
  await expect(start).toBeDisabled();
  await button(page, 'Опустить узел').click();
  release();
  await expect(page.getByText(/Готово.*устарел/)).toBeVisible();
  expect(sent).toHaveLength(2);
  expect(sent[1]).toEqual(sent[0]);
  expect(sent[0]?.key).toBeTruthy();
  expect(sent[0]?.body).toContain('"price":9007199254740993');
  expect(sent[0]?.body).toContain('"period":{"preset":"yesterday"}');
  expect(requests).toHaveLength(2);
  await button(page, 'Свойства').click();
  await button(page, 'Схема').click();
  await expect(page.getByText(/устарел/)).toBeVisible();
  await button(page, 'Параметры').click();
  await expect(page.getByLabel('Цена')).toHaveValue('9007199254740993');
});

test('@F26 незавершённое ограничение не ломает схему', async ({ page }) => {
  await open(page, { parameters: [{ name: 'n', type: 'integer', default: 1, minimum: 'x' }] });
  await expect(button(page, 'Предпросмотр узла')).toBeDisabled();
  await expect(page.getByText('Проверьте параметры отчёта в свойствах.')).toBeVisible();
  await button(page, 'JSON').click();
  await expect(button(page, 'Схема')).toBeVisible();
});

test('@F26 локальная отмена в параметрах и очистка результата при выходе', async ({ page }) => {
  await mock(page, { tables: [{ name: 'private_data', columns: [], rows: [], row_count: 0 }] });
  await open(page, {
    uses_period: false,
    parameters: [{ name: 'city', type: 'string', title: 'Город' }],
  });
  await button(page, 'Выбрать a').click();
  await button(page, 'Опустить узел').click();
  await button(page, 'Параметры').click();
  const city = page.getByLabel('Город');
  await city.pressSequentially('test');
  await city.press('Control+z');
  await expect(city).toHaveValue('');
  await expect(button(page, 'Отменить')).toBeEnabled();
  await button(page, 'Предпросмотр узла').click();
  await expect(page.getByText('private_data · Нет строк · 0')).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => {
    const ch = new BroadcastChannel('prism-session');
    ch.postMessage('ended');
    ch.close();
  });
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(page.getByText(/private_data/)).toHaveCount(0);
});

test('@R05 Тест нового документа скрывает чужие файлы и очищает просмотр при выходе', async ({
  page,
}) => {
  await open(page);
  await page.goto('/reports/new');
  await button(page, 'JSON').click();
  await page.getByLabel('JSON отчёта').fill(
    JSON.stringify({
      schema_version: 2,
      name: 'SLA',
      title: 'Приватный расчёт',
      uses_period: false,
      nodes: [{ id: 'a', component: 'snk.report', properties: { formats: ['csv'] } }],
    }),
  );
  await button(page, 'Применить').click();
  const id = '00000000-0000-4000-8000-000000000001';
  const path = '/api/v1/runs/' + id;
  const url = path + '/artifacts/' + id;
  let owner = 'other';
  let reads = 0;
  await page.route('**/api/v1/runs/test', (route) =>
    route.fulfill({ status: 202, json: { run_id: id, status_url: path } }),
  );
  await page.route('**' + path, (route) =>
    route.fulfill({
      json: {
        id,
        actor_id: owner,
        report_id: null,
        type: 'test',
        mode: 'test',
        state: 'succeeded',
        created_at: new Date(),
        nodes: [],
        deliveries: [],
        artifacts: [
          {
            id,
            export_node: 'a',
            format: 'html',
            name: 'private.html',
            size_bytes: 64,
            expires_at: new Date(Date.now() + 3600000),
            download_url: url,
          },
        ],
      },
    }),
  );
  await page.route('**' + url, (route) => {
    reads++;
    return route.fulfill({ contentType: 'text/html', body: '<p>Приватный расчёт</p>' });
  });
  await button(page, 'Тестовый запуск').click();
  await expect(page.getByRole('dialog')).toContainText('Результат недоступен.');
  await expect(button(page, 'Скачать')).toHaveCount(0);
  expect(reads).toBe(0);
  await button(page, 'К редактору').click();
  owner = 'editor';
  await button(page, 'Тестовый запуск').click();
  await expect(
    page.frameLocator('iframe').frameLocator('iframe').getByText('Приватный расчёт'),
  ).toBeVisible();
  await button(page, 'Скачать').click();
  await expect(button(page, 'Скачать private.html')).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page.getByText('private.html')).toHaveCount(0);
});

test('@R17 верхняя граница панели меняет высоту без потери выборки и параметров', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  const requests = await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [{ name: 'id', type: 'integer' }],
        rows: Array.from({ length: 50 }, (_, i) => [i]),
        row_count: 50,
      },
    ],
  });
  await open(page, {
    nodes: [
      { id: 'b', component: 'src.http' },
      { id: 'a', component: 'src.http' },
    ],
    uses_period: false,
    parameters: [{ name: 'city', type: 'string', title: 'Город' }],
  });
  await button(page, 'Выбрать a').click();
  await button(page, 'Параметры').click();
  const city = page.getByLabel('Город');
  await city.fill('Омск');
  const start = button(page, 'Предпросмотр узла');
  await start.click();
  const cells = page.getByRole('cell');
  await expect(cells).toHaveCount(50);
  const handle = page.getByRole('separator', { name: 'Высота панели данных' });
  await expect(handle).toHaveCSS('cursor', 'ns-resize');
  const canvas = page.locator('.react-flow');
  const canvasHeight = () => canvas.evaluate((el) => el.clientHeight);
  const value = () => handle.getAttribute('aria-valuenow');
  async function drag(y: number) {
    await handle.hover();
    await page.mouse.down();
    await page.mouse.move(640, y, { steps: 5 });
    await page.mouse.up();
    expect(await canvas.evaluate((el) => el.getBoundingClientRect().bottom)).toBeLessThanOrEqual(
      await handle.evaluate((el) => el.getBoundingClientRect().top),
    );
    await expect(start).toBeInViewport();
  }
  await expect(cells.nth(7)).not.toBeInViewport();
  for (const tab of ['Результат', 'Поля', 'Параметры']) {
    const current = button(page, tab);
    if (tab !== 'Результат') await current.click();
    await drag(0);
    expect(await value()).toBe(await handle.getAttribute('aria-valuemax'));
    if (tab === 'Результат') await expect(cells.nth(7)).toBeInViewport({ ratio: 1 });
    const small = await canvasHeight();
    expect(small).toBeGreaterThan(0);
    await drag(719);
    expect(await value()).toBe(await handle.getAttribute('aria-valuemin'));
    const before = await canvasHeight();
    expect(before).toBeGreaterThan(small);
    await handle.press('ArrowUp');
    await expect(handle).toHaveCSS('outline-style', 'solid');
    expect(await canvasHeight()).toBeLessThan(before);
    await handle.press('ArrowDown');
    expect(await canvasHeight()).toBe(before);
    await expect(current).toHaveAttribute('aria-expanded', 'true');
    await expect(start).toBeEnabled();
  }
  await expect(city).toHaveValue('Омск');
  await button(page, 'Свернуть данные').click();
  await expect(handle).toHaveCount(0);
  await button(page, 'Развернуть данные').click();
  await expect(cells).toHaveCount(50);
  await expect(button(page, 'Выбрать a')).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Отменить')).toBeDisabled();
  expect(requests).toHaveLength(1);
});
