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
