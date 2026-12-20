import { contracts } from './contracts';
import { test, expect } from '@playwright/test';

const me = {
  id: 'editor',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'editor',
  source: 'local',
  permissions: [],
  groups: ['Север'],
  must_change_password: false,
  telegram_linked: false,
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};
const opaque = String.raw`"x-ui":{"huge":1e200000,"zero":"\u0000"}`;
const dsl = `{"schema_version":2,"name":"Sales","title":"Продажи",${opaque},"nodes":[{"id":"a"},{"id":"b"}]}`;
test.beforeEach(async ({ page }) => {
  await contracts(page);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      body: `{"id":"42","dsl":${dsl},"version":1,"revision":1,"archived":false}`,
    }),
  );
});
test('@F19 правка заголовка сохраняет точные фрагменты, 422 ведёт к полю', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (req) => {
    if (req.method() !== 'GET') requests.push(req.url());
  });
  const fields = Array.from({ length: 100 }, (_, i) => ({
    path: i ? '/unknown/' + i : '/dsl/x-ui/huge',
    message: 'Ошибка ' + i,
    code: 'invalid',
  }));
  await page.route('**/api/v1/reports/42/validate', (r) => {
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    expect(r.request().postData()).toBe(`{"dsl":${dsl.replace('Продажи', 'Новый')}}`);
    return r.fulfill({ status: 422, json: { fields, truncated: true } });
  });
  await page.goto('/reports/42/edit');
  await expect(page.getByLabel('Имя', { exact: true })).toHaveJSProperty('readOnly', true);
  await page.getByLabel('Заголовок', { exact: true }).fill('Новый');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await expect(source).toHaveValue(dsl.replace('Продажи', 'Новый'));
  await page.getByRole('button', { name: 'Проверить', exact: true }).click();
  await expect(page.getByText(/первые 100 ошибок/)).toBeVisible();
  await expect(page.locator('ol li')).toHaveCount(100);
  await page.locator('ol li button').first().click();
  await expect(source).toBeFocused();
  expect(
    await source.evaluate((el: HTMLTextAreaElement) =>
      el.value.slice(el.selectionStart, el.selectionEnd),
    ),
  ).toBe('1e200000');
  expect(requests).toHaveLength(1);
});

for (const status of [200, 422])
  test('@F19 перестановка узлов во время проверки ' + status, async ({ page }) => {
    let finish!: () => void;
    const wait = new Promise<void>((resolve) => {
      finish = resolve;
    });
    await page.route('**/api/v1/reports/validate', async (r) => {
      await wait;
      await r.fulfill({
        status,
        json:
          status === 200
            ? { valid: true }
            : {
                fields: [
                  { path: '/nodes/0/properties/sql', message: 'Старая ошибка', code: 'invalid' },
                ],
              },
      });
    });
    await page.goto('/reports/new');
    await page.getByText('JSON', { exact: true }).click();
    const source = page.getByLabel('JSON отчёта');
    const apply = page.getByRole('button', { name: 'Применить', exact: true });
    await source.fill('{\n"x":}');
    await apply.click();
    await expect(page.getByText(/Строка 2, столбец/)).toBeVisible();
    await source.fill(dsl);
    await apply.click();
    const started = page.waitForRequest('**/reports/validate');
    await page.getByText('Проверить', { exact: true }).click();
    expect((await started).postData()).toBe(`{"dsl":${dsl}}`);
    await source.fill(dsl.replace('{"id":"a"},{"id":"b"}', '{"id":"b"},{"id":"a"}'));
    await apply.click();
    finish();
    await expect(page.getByText('Проверить', { exact: true })).toBeEnabled();
    await expect(page.getByText(/Старая ошибка|Проверка пройдена/)).toHaveCount(0);
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(source).toHaveValue(dsl);
    await page.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(source).toHaveValue(/\[\{"id":"b"/);
  });

test('@F19 журнал, новая ревизия, отмена ухода и сброс', async ({ page }) => {
  await page.route('**/api/v1/runs**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Черновик');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await source.fill('{');
  await page.getByRole('link', { name: 'Журнал' }).click();
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      body: `{"id":"42","dsl":${dsl},"version":1,"revision":2,"archived":false}`,
    }),
  );
  await page.getByText('Вернуться к черновику').click();
  await expect(page.getByText(/Отчёт на сервере изменился/)).toBeVisible();
  await expect(source).toHaveValue('{');
  await page.getByText('Свойства', { exact: true }).click();
  await expect(title).toHaveValue('Черновик');
  await page.getByText('JSON', { exact: true }).click();
  await expect(source).toHaveValue('{');
  await page.locator('header a[href="/profile"]').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('Отмена')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(source).toHaveValue('{');
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await dialog.getByText('Сбросить', { exact: true }).click();
  await page.getByText('Свойства', { exact: true }).click();
  await expect(title).toHaveValue('Продажи');
});

test('@F19 истечение сессии, возврат владельца и выход в соседней вкладке', async ({ page }) => {
  let active = true;
  await page.route('**/api/v1/auth/me', (r) =>
    active ? r.fulfill({ json: me }) : r.fulfill({ status: 401 }),
  );
  await page.route('**/api/v1/runs**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/new');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Секрет');
  await page.getByRole('link', { name: 'Журнал' }).click();
  active = false;
  await page.getByText('Вернуться к черновику').click();
  const login = page.getByRole('button', { name: 'Войти' });
  await expect(login).toBeVisible();
  await expect(title).toHaveCount(0);
  active = true;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(title).toHaveValue('Секрет');
  active = false;
  await page.evaluate(() => {
    const ch = new BroadcastChannel('prism-session');
    ch.postMessage('ended');
    ch.close();
  });
  await expect(login).toBeVisible();
  active = true;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(title).toHaveValue('');
});

test('@F19 смена учётки и отзыв права очищают историю и буфер', async ({ page }) => {
  let current = me;
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: current }));
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Не показывать');
  current = { ...me, id: 'other' };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(title).toHaveValue('Продажи');
  await expect(page.getByRole('button', { name: 'Отменить', exact: true })).toBeDisabled();
  await title.fill('Нельзя');
  current = { ...current, role: 'viewer' };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL(/\/reports$/);
  await expect(title).toHaveCount(0);
  current = { ...current, role: 'editor' };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.getByText('Создать отчёт').click();
  await expect(title).toHaveValue('');
});

test('@F19 отказ CSRF оставляет ввод для ручной проверки', async ({ page }) => {
  let n = 0;
  await page.route('**/api/v1/reports/validate', (r) =>
    ++n === 1
      ? r.fulfill({ status: 403, json: { error: 'csrf_failed' } })
      : r.fulfill({ json: { valid: true } }),
  );
  await page.goto('/reports/new');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Повтор');
  const check = page.getByText('Проверить', { exact: true });
  await check.click();
  await expect(page.getByText(/Обновите профиль/)).toBeVisible();
  await expect(title).toHaveValue('Повтор');
  expect(n).toBe(1);
  await check.click();
  await expect(page.getByText('Проверка пройдена')).toBeVisible();
  await expect(page.getByText(/Обновите профиль/)).toHaveCount(0);
});

test('@F19 повтор команды после локальной отмены в поле кода', async ({ page }) => {
  await page.goto('/reports/new');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  const initial = await source.inputValue();
  await source.fill(initial + ' ');
  await page.getByText('Применить', { exact: true }).click();
  await source.press('Control+End');
  await source.press('a');
  await source.press('Control+z');
  await expect(source).toHaveValue(initial + ' ');
  await source.press('Control+z');
  await expect(source).toHaveValue(initial);
  await source.press('Control+y');
  await expect(source).toHaveValue(initial + ' ');
});

test('@F19 архив доступен только для чтения', async ({ page }) => {
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      body: `{"id":"42","dsl":${dsl},"version":1,"revision":1,"archived":true}`,
    }),
  );
  await page.goto('/reports/42/edit');
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveJSProperty('readOnly', true);
  await page.getByText('JSON', { exact: true }).click();
  await expect(page.getByLabel('JSON отчёта')).toHaveJSProperty('readOnly', true);
  await expect(page.getByText('Проверить', { exact: true })).toHaveCount(0);
});

test('@F19 отмена и повтор после смены ревизии в журнале', async ({ page }) => {
  await page.route('**/api/v1/runs**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Вернуть');
  await page.getByRole('link', { name: 'Журнал' }).click();
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      body: `{"id":"42","dsl":${dsl},"version":1,"revision":2,"archived":false}`,
    }),
  );
  await page.getByText('Вернуться к черновику').click();
  await expect(title).toHaveValue('Вернуть');
  await page.keyboard.press('Control+z');
  await expect(title).toHaveValue('Продажи');
  await page.keyboard.press('Control+y');
  await expect(title).toHaveValue('Вернуть');
});

test('@F19 повторный переход назад после отмены и отказ от правок', async ({ page }) => {
  await page.route(/\/api\/v1\/reports\?/, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  await page.getByText('Создать отчёт').click();
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Проверка');
  await page.goBack();
  const dialog = page.getByRole('dialog');
  await dialog.getByText('Отмена').click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/reports\/new$/);
  await expect(title).toHaveValue('Проверка');
  await page.evaluate(() => history.back());
  await dialog.getByText('Отбросить', { exact: true }).click();
  await page.getByText('Создать отчёт').click();
  await expect(title).toHaveValue('');
});

test('@F19 истечение входа не снимает защиту перехода назад', async ({ page }) => {
  let active = true;
  await page.route('**/api/v1/auth/me', (r) =>
    active ? r.fulfill({ json: me }) : r.fulfill({ status: 401 }),
  );
  await page.route(/\/api\/v1\/reports\?/, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  await page.getByText('Создать отчёт').click();
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Вернуть владельцу');
  active = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByRole('button', { name: 'Войти' })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/reports\/new$/);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  active = true;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.getByRole('dialog').getByText('Отмена').click();
  await expect(title).toHaveValue('Вернуть владельцу');
});
