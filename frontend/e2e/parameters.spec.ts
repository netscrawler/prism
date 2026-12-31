import { readerRights } from './report-rights';
import { test, expect } from '@playwright/test';

const me = {
  id: 'viewer',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'viewer',
  source: 'local',
  permissions: [],
  groups: ['Север'],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Berlin',
};
const report = {
  id: '1',
  revision: 1,
  name: 'sales',
  title: 'Продажи',
  active: true,
  ...readerRights,
  uses_period: true,
  default_period: 'today',
  period_presets: ['today', 'week'],
  parameters: [{ name: 'city', title: 'Город', type: 'string', required: true, has_options: true }],
  outputs: [{ node_id: 'file', title: 'Сводка', formats: ['pdf'] }],
};
test.use({ timezoneId: 'America/New_York' });
test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route('**/api/v1/reports/1', (r) => r.fulfill({ json: report }));
});
test('@F09 границы в зоне отчётов и варианты после 202', async ({ page }) => {
  const calls: string[] = [];
  await page.route('**/params/city/options', (r) => {
    calls.push('options');
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    return r.fulfill({ status: 202, json: { wait_id: 'key', status: 'refreshing' } });
  });
  const source = Array.from({ length: 1001 }, (_, i) => 'Город ' + i);
  await page.route('**/view-status', (r) => {
    calls.push('status');
    expect(r.request().headers()['x-view-wait']).toBe('key');
    return r.fulfill({ json: { values: source.slice(0, 1000) } });
  });
  await page.goto('/reports/1');
  await expect(page.getByText('Продажи', { exact: true }).last()).toBeVisible();
  await page.getByRole('combobox', { name: 'Период', exact: true }).selectOption('custom');
  for (const [start, end, hours] of [
    ['03-29', '03-30', 23],
    ['10-25', '10-26', 25],
  ] as const) {
    await page.getByLabel('Начало', { exact: false }).fill('2026-' + start + 'T00:00');
    await page.getByLabel('Конец', { exact: false }).fill('2026-' + end + 'T00:00');
    await expect(page.getByText(new RegExp(hours + ' ч'))).toBeVisible();
  }
  expect(calls).toEqual([]);
  await page.getByRole('button', { name: /Варианты/ }).click();
  await expect(page.getByText(/Показано до 1000/)).toBeVisible();
  const options = page.getByRole('combobox', { name: 'Выбор · Город' });
  await expect(options).toBeFocused();
  await expect(options.locator('option:enabled')).toHaveCount(1000);
  await page.getByRole('textbox', { name: /Город/ }).fill(source[1000]!);
  await page.evaluate(() => {
    window.dispatchEvent(new Event('focus'));
    window.dispatchEvent(new Event('online'));
  });
  expect(calls).toEqual(['options', 'status']);
  await expect(page.getByRole('textbox', { name: /Город/ })).toHaveValue(source[1000]!);
});

test('@D10 № 114 ошибка источника «Регион» сохраняет ручной ввод и позволяет повторить запрос', async ({
  page,
}) => {
  const region = {
    name: 'region',
    title: 'Регион',
    type: 'string',
    required: true,
    has_options: true,
  };
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({ json: { ...report, parameters: [region] } }),
  );
  let starts = 0;
  await page.route('**/params/region/options', (r) =>
    ++starts === 1
      ? r.fulfill({
          status: 422,
          json: { error: 'invalid_options_column', message: 'data.unknown_column' },
        })
      : r.fulfill({ json: { values: [] } }),
  );
  await page.goto('/reports/1');
  const input = page.getByRole('textbox', { name: 'Регион' });
  await input.fill('Север');
  expect(starts).toBe(0);
  await page.getByRole('button', { name: 'Варианты · Регион' }).press('Enter');
  await expect(page.getByRole('alert')).toContainText(/Регион.*вручную/);
  await expect(page.getByRole('alert')).not.toContainText(
    /unknown_column|Проверьте введённые данные/,
  );
  await expect(input).toHaveValue('Север');
  await page.getByRole('button', { name: 'Обновить варианты · Регион' }).press('Enter');
  await expect(page.getByText(/Вариантов нет/)).toBeFocused();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(input).toHaveValue('Север');
  expect(starts).toBe(2);
});

test('@F09 ручной ввод, повтор после ошибки, пустые варианты и сброс без периода', async ({
  page,
}) => {
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({
      json: {
        ...report,
        uses_period: false,
        parameters: [
          ...report.parameters,
          { name: 'only', type: 'boolean', default: false },
          { name: 'count', type: 'integer', default: 0 },
        ],
      },
    }),
  );
  let starts = 0;
  await page.route('**/params/city/options', (r) =>
    ++starts === 1
      ? r.fulfill({ status: 410, json: { error: 'expired' } })
      : r.fulfill({ json: { values: [] } }),
  );
  await page.goto('/reports/1');
  const city = page.getByRole('textbox', { name: 'Город' });
  await city.fill('Москва');
  await expect(page.getByRole('combobox', { name: 'Период' })).toHaveCount(0);
  await page.getByRole('button', { name: /Варианты/ }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  expect(starts).toBe(1);
  await page.getByRole('button', { name: /Обновить варианты/ }).click();
  await expect(page.getByText(/Вариантов нет/)).toBeVisible();
  await expect(city).toHaveValue('Москва');
  await page.getByLabel('count').fill('9007199254740993');
  await page.getByRole('combobox', { name: 'only' }).selectOption('true');
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(page.getByLabel('count')).toHaveValue('0');
  await expect(page.getByRole('combobox', { name: 'only' })).toHaveValue('false');
  await expect(city).toHaveValue('');
});
for (const [status, error] of [
  [404, 'not_found'],
  [409, 'view_revision_changed'],
] as const) {
  test('@F09 повторная проверка карточки после ' + status, async ({ page }) => {
    await page.route('**/params/city/options', (r) => r.fulfill({ status, json: { error } }));
    await page.goto('/reports/1');
    await page.getByRole('textbox', { name: 'Город' }).fill('Москва');
    await page.getByRole('button', { name: /Варианты/ }).click();
    await expect(page.getByRole('alert')).toContainText(
      status === 404 ? 'недоступен' : 'изменился',
    );
    await expect(page.getByRole('form')).toHaveCount(0);
    await page.getByRole('button', { name: 'Обновить отчёт' }).click();
    await expect(page.getByRole('textbox', { name: 'Город' })).toHaveValue('');
  });
}

test('@F09 после утраты доступа скрывает карточку и очищает ввод до нового чтения', async ({
  page,
}) => {
  let allowed = true;
  await page.route('**/api/v1/reports/1', (r) =>
    allowed
      ? r.fulfill({ json: report })
      : r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await page.route('**/params/city/options', (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await page.goto('/reports/1');
  const city = page.getByRole('textbox', { name: 'Город' });
  await city.fill('Москва');
  allowed = false;
  await page.getByRole('button', { name: /Варианты/ }).click();
  const refresh = page.getByRole('button', { name: 'Обновить отчёт' });
  const denied = page.waitForResponse('**/api/v1/reports/1');
  await refresh.click();
  expect((await denied).status()).toBe(404);
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByText('Продажи', { exact: true })).toHaveCount(0);
  await expect(refresh).toHaveCount(0);
  allowed = true;
  await page.reload();
  await expect(city).toHaveValue('');
});
