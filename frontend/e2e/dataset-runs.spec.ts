import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const run = id.slice(0, -1) + '3';

test('Запуски набора — страницы и ссылка на ошибку для зрителя', async ({ page }) => {
  await session(page, 'viewer');
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({ json: { id, name: 'Заказы', level: 'view' } }),
  );
  await page.route('**/api/v1/runs?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('dataset_id')).toBe(id);
    const second = params.get('offset') === '50';
    return r.fulfill({
      json: {
        total: 51,
        items: [
          {
            id: run,
            mode: 'dataset',
            dataset_id: id,
            dataset_version: second ? 1 : 2,
            created_at: '2026-12-28T07:15:00Z',
            state: second ? 'failed' : 'succeeded',
            artifacts: [],
          },
        ],
      },
    });
  });
  await page.goto(path + '/runs');
  await expect(page.getByRole('cell', { name: '2', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Правила оповещений' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(page.getByRole('cell', { name: 'Ошибка' })).toBeVisible();
  await expect(page.locator('tbody a')).toHaveAttribute('href', '/runs/' + run);
});

test('Запуски набора — повтор, пустой журнал и переход к правилам', async ({ page }) => {
  await session(page);
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({ json: { id, name: 'Заказы', level: 'view' } }),
  );
  await page.route('**/api/v1/runs?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/runs?*', (r) => r.fulfill({ status: 500, json: {} }), { times: 1 });
  await page.goto(path + '/runs');
  await page.getByRole('button', { name: 'Повторить' }).click();
  await expect(page.getByText('Запусков пока нет.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Правила оповещений' })).toHaveAttribute(
    'href',
    '/alert-rules',
  );
});

test('Право использования не открывает журнал и доступ даже по прямой ссылке', async ({ page }) => {
  await session(page);
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({ json: { id, name: 'Заказы', level: 'use' } }),
  );
  const requests: string[] = [];
  page.on('request', (r) => {
    if (/api\/v1\/(runs|connections|datasets\/[^/]+\/access)/.test(r.url())) requests.push(r.url());
  });
  for (const tab of ['runs', 'access']) {
    await page.goto(path + '/' + tab);
    await expect(page).toHaveURL(path);
    await expect(page.locator('nav[aria-label="Разделы набора данных"] a')).toHaveCount(2);
  }
  expect(requests).toEqual([]);
});
