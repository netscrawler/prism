import { expect, test, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;
const item = { id, name: 'Заказы', level: 'edit', published: true, published_materialized: true };
const definition = { schema_version: 2, nodes: [], outputs: [] };
const run = 'Обновить опубликованные данные';

test('Ручное обновление относится к публикации и не записывает черновик', async ({ page }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: item }));
  await page.route(api + '/draft', (r) => {
    expect(r.request().method()).toBe('GET');
    return r.fulfill({ headers: { ETag: '"1"' }, json: { name: item.name, definition } });
  });
  let requests = 0;
  let release!: (r: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    release = resolve;
  });
  await page.route(api + '/refresh', (r) => {
    const request = r.request();
    expect(request.method()).toBe('POST');
    expect(request.postData()).toBeNull();
    expect(request.headers()['if-match']).toBeUndefined();
    expect(request.headers()['x-csrf-token']).toBe('csrf');
    if (++requests === 1) return release(r);
    return r.fulfill({ status: 422, json: { error: 'validation_failed' } });
  });
  await page.goto(path + '/refresh');
  const button = page.getByRole('button', { name: run });
  await button.click();
  await expect(button).toBeDisabled();
  await (await pending).fulfill({ status: 204 });
  await expect(page.getByText('Опубликованные данные обновлены.')).toBeVisible();
  await button.click();
  await expect(page.getByRole('alert')).toContainText('Проверьте');
  expect(requests).toBe(2);
  await page.route(api + '/publish', (r) =>
    r.fulfill({ headers: { ETag: '"2"' }, json: { version: 2 } }),
  );
  await page.getByRole('button', { name: 'Опубликовать', exact: true }).click();
  await expect(page.getByText('Опубликована версия 2.')).toBeVisible();
  await expect(button).toHaveCount(0);
});

test('Черновик с материализацией не даёт запуск, при отзыве остаются только открытые настройки', async ({
  page,
}) => {
  await session(page);
  let level = 'manage';
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...item,
        level,
        published_materialized: false,
        draft_materialized: true,
        graph: definition,
      },
    }),
  );
  await page.route(api + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        name: item.name,
        definition: { ...definition, materialization: { cron: '0 8 * * *', combinations: [{}] } },
      },
    }),
  );
  await page.goto(path + '/refresh');
  await expect(page.getByText('Сохранить черновик')).toBeVisible();
  await expect(page.getByRole('button', { name: run })).toHaveCount(0);
  level = 'view';
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Режим черновика')).toBeVisible();
  await expect(page.getByText('Материализация')).toBeVisible();
  await expect(page.getByText('Сохранить черновик')).toHaveCount(0);
  level = 'use';
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL(path);
  await expect(page.getByRole('link', { name: 'Обновление' })).toHaveCount(0);
});

test('Новая публикация не наследует сообщение об обновлении предыдущей', async ({ page }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: item }));
  await page.route('**/api/v1/dictionaries', (r) => r.fulfill({ json: { connections: [] } }));
  await page.route(api + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        name: item.name,
        definition: { ...definition, materialization: { combinations: [{}] } },
      },
    }),
  );
  await page.route(api + '/refresh', (r) => r.fulfill({ status: 204 }));
  await page.route(api + '/publish', (r) =>
    r.fulfill({ headers: { ETag: '"2"' }, json: { version: 2 } }),
  );
  await page.goto(path + '/refresh');
  await expect(page.getByRole('combobox', { name: 'Режим', exact: true })).toBeVisible();
  const button = page.getByRole('button', { name: run });
  await button.click();
  const success = page.getByText('Опубликованные данные обновлены.');
  await expect(success).toBeVisible();
  await page.getByRole('button', { name: 'Опубликовать', exact: true }).click();
  await expect(page.getByText('Опубликована версия 2.')).toBeVisible();
  await expect(success).toHaveCount(0);
  await expect(button).toBeEnabled();
});
