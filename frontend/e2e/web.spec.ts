import { expect, test } from '@playwright/test';

test('@F01 прямая ссылка переживает обновление без внешних ресурсов', async ({ page, baseURL }) => {
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
  );
  const otherOrigins: string[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).origin !== new URL(baseURL!).origin) {
      otherOrigins.push(request.url());
    }
  });

  expect((await page.goto('/reports/42'))?.status()).toBe(200);
  await expect(page).toHaveTitle('Вход — Prism');
  await expect(page.getByRole('link', { name: 'К содержимому' })).toHaveCount(0);
  const brand = page.getByRole('form').getByText('Prism', { exact: true });
  await expect(brand).toBeVisible();
  const logo = brand.locator('img');
  await expect(logo).toHaveAttribute('alt', '');
  await expect
    .poll(() => logo.evaluate((img: HTMLImageElement) => img.naturalWidth))
    .toBeGreaterThan(0);
  const title = page.getByRole('heading', { name: 'Кабинет отчётов' });
  await expect(title).toBeVisible();
  expect((await page.reload())?.status()).toBe(200);
  await expect(title).toBeVisible();
  await expect(page).toHaveURL(/\/reports\/42$/);
  expect(otherOrigins).toEqual([]);
});

test('@F01 отсутствующий файл и API сохраняют собственные ответы', async ({ request }) => {
  const asset = await request.get('/assets/missing.js');
  expect(asset.status()).toBe(404);
  expect(asset.headers()['content-type']).not.toContain('text/html');

  const api = await request.get('/api/v1/missing');
  expect(api.status()).toBe(404);
  expect(api.headers()['content-type']).toContain('application/json');

  const post = await request.post('/reports/42');
  expect(post.status()).toBe(404);
  expect(post.headers()['content-type']).not.toContain('text/html');
});

test('@F01 клавиатура и отказ от обновления сохраняют ввод', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 720 });
  await page.goto('/');
  const theme = page.getByRole('button', { name: 'Тема Тёмная' });
  await expect(theme).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(theme).toBeFocused();
  await expect(theme).toHaveCSS('outline-width', '2px');
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(7, 9, 15)');
  await expect(page.locator('body')).toHaveCSS('font-size', '13px');
  await page.keyboard.press('Space');
  await page.getByRole('button', { name: 'Светлая', exact: true }).press('Enter');
  await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(250, 251, 253)');

  await page.evaluate(() => {
    const input = document.createElement('textarea');
    input.setAttribute('aria-label', 'Черновик для проверки обновления');
    document.querySelector('main')!.append(input);
  });
  const draft = page.getByRole('textbox', { name: 'Черновик для проверки обновления' });
  await draft.fill('Несохранённые данные');
  await page.evaluate(() =>
    window.dispatchEvent(new Event('vite:preloadError', { cancelable: true })),
  );
  const update = page.getByRole('region', { name: 'Доступна новая версия кабинета' });
  await expect(update.getByRole('alert')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Позже' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(update).toHaveCount(0);
  await expect(draft).toBeFocused();
  await expect(draft).toHaveValue('Несохранённые данные');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
});

test('@F01 неизвестный адрес отображает страницу 404', async ({ page }) => {
  expect((await page.goto('/unknown-page'))?.status()).toBe(404);
  await expect(page.getByRole('heading', { name: 'Страница не найдена' })).toBeVisible();
  await page.getByRole('link', { name: 'В кабинет' }).click();
  await expect(page.getByRole('heading', { name: 'Кабинет отчётов' })).toBeVisible();
});

test('@F01 при исчезновении входного модуля можно перезагрузить страницу', async ({ page }) => {
  await page.route(/\/assets\/index-[^/]+\.js$/, (route) =>
    route.fulfill({ status: 404, contentType: 'text/plain', body: 'Файл отсутствует' }),
  );
  expect((await page.goto('/reports/42'))?.status()).toBe(200);
  const retry = page.getByRole('link', { name: 'обновите её' });
  await expect(retry).toBeVisible();
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(7, 9, 15)');
  await page.unrouteAll();
  await retry.click();
  await expect(page.getByRole('heading', { name: 'Кабинет отчётов' })).toBeVisible();
});
