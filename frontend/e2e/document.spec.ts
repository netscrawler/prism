import { ownerRights } from './report-rights';
import { accountAction, avatar } from './account-menu';
import { contracts } from './contracts';
import { test, expect, type Route } from '@playwright/test';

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
  personal_delivery: { email: null, telegram: null },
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
      body: `{"id":"42","actions":${JSON.stringify(ownerRights.actions)},"dsl":${dsl},"version":1,"revision":1,"active":false,"archived":false}`,
    }),
  );
});
test('@D05 № 132 переход в неприменённый JSON сохраняет курсор и историю', async ({ page }) => {
  await page.goto('/reports/new');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('JSON').click();
  const source = page.getByLabel('JSON отчёта');
  const first = '{"title":  "Продажи"';
  const broken = first + '\r\n'.repeat(93);
  await source.fill(first);
  await source.fill(broken);
  await button('Схема').click();
  await button('JSON').click();
  await source.evaluate((field) => (field.scrollTop = 0));
  await button('Применить').click();
  await expect(page.getByRole('alert')).toContainText('Строка 94, столбец 1');
  const jump = button('Перейти к ошибке');
  await jump.press('Enter');
  await expect(source).toBeFocused();
  const visible = broken.replaceAll('\r\n', '\n');
  await expect(source).toHaveValue(visible);
  await expect(source).toHaveJSProperty('selectionStart', visible.length);
  await expect(source).toHaveJSProperty('selectionEnd', visible.length);
  await expect(page.locator('pre mark', { hasText: '94' })).toBeInViewport();
  expect(await source.evaluate((field) => field.scrollTop)).toBeGreaterThan(0);
  await source.press('Control+z');
  await expect(source).toHaveValue(first);
  await expect(jump).toHaveCount(0);
  await button('Применить').click();
  await jump.click();
  await expect(source).toHaveJSProperty('selectionStart', first.length);
  await source.press('Control+y');
  await expect(source).toHaveValue(visible);
});

test('@R15 просмотр компактного JSON не меняет документ и историю', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', (request) => {
    if (request.method() !== 'GET') writes.push(request.url());
  });
  await page.goto('/reports/42/edit');
  await page.getByText('JSON', { exact: true }).click();
  await expect(page.getByLabel('JSON отчёта')).toHaveValue(/\n  "x-ui": \{\n    "huge": 1e200000,/);
  await expect(page.getByText('Без изменений', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Отменить', exact: true })).toBeDisabled();
  await page.getByText('Свойства', { exact: true }).click();
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveValue('Продажи');
  expect(writes).toEqual([]);
});

test('@R15 возврат исходного значения в JSON снимает признак изменений', async ({ page }) => {
  await page.goto('/reports/42/edit');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  const initial = await source.inputValue();
  const apply = page.getByRole('button', { name: 'Применить', exact: true });
  await source.fill(initial.replace('Продажи', 'Январь'));
  await apply.click();
  await source.fill(initial);
  await apply.click();
  await expect(page.getByText('Без изменений', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled();
});

test('@R15 вставка и завершение ввода сохраняют курсор и обе истории', async ({ page }) => {
  await page.goto('/reports/42/edit');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  const initial = await source.inputValue();
  await source.selectText();
  await page.keyboard.insertText(dsl.replace('Продажи', 'Январь'));
  const changed = initial.replace('Продажи', 'Январь');
  await expect(source).toHaveValue(changed);
  await source.press('Control+z');
  await expect(source).toHaveValue(initial);
  await expect(page.getByText('Без изменений', { exact: true })).toBeVisible();
  await source.press('Control+Shift+z');
  await expect(source).toHaveValue(changed);
  await page.getByText('Применить', { exact: true }).click();
  await page.getByText('Свойства', { exact: true }).click();
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveValue('Январь');
  await page.getByText('JSON', { exact: true }).click();
  await source.press('Control+z');
  await expect(source).toHaveValue(initial);
  await source.press('Control+y');
  await expect(source).toHaveValue(changed);

  await source.press('Control+End');
  await source.press('x');
  await source.press('Backspace');
  await expect(source).toHaveValue(changed);
  await source.press('Control+z');
  await expect(source).toHaveValue(changed + 'x');
  await source.press('Control+y');
  await expect(source).toHaveValue(changed);

  const incomplete = '{"name":"Sales","x-ui":{"n":-0';
  await source.fill(incomplete + ',"nodes":[]}');
  await source.evaluate(
    (el: HTMLTextAreaElement, offset) => el.setSelectionRange(offset, offset),
    incomplete.length,
  );
  await source.press('0');
  await source.press('Backspace');
  await expect(source).toHaveValue(incomplete + ',"nodes":[]}');
  await expect(source).toHaveJSProperty('selectionStart', incomplete.length);
  await page.keyboard.insertText('}');
  const nested = '{\n  "name": "Sales",\n  "x-ui": {\n    "n": -0\n  },\n  "nodes": []\n}';
  await expect(source).toHaveValue(nested);
  await expect(source).toHaveJSProperty('selectionStart', nested.indexOf('},') + 1);
  await source.press('Control+z');
  await expect(source).toHaveValue(incomplete + ',"nodes":[]}');
  await source.press('Control+y');
  await expect(source).toHaveValue(nested);

  await source.fill('{"x":}');
  await source.press('ArrowLeft');
  await source.press('1');
  await source.press('2');
  await expect(source).toHaveValue('{\n  "x": 12\n}');
  await expect(source).toHaveJSProperty('selectionStart', '{\n  "x": 12'.length);
  await source.fill('{"x":1,"x":2}');
  await page.getByText('Применить', { exact: true }).click();
  await expect(page.getByText(/Повтор ключа.*Строка 3, столбец 3/)).toBeVisible();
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
    return r.fulfill({
      status: 422,
      json: { fields, truncated: true, request_id: 'truncated-id' },
    });
  });
  await page.goto('/reports/42/edit');
  await expect(page.getByLabel('Имя', { exact: true })).toHaveJSProperty('readOnly', true);
  await page.getByLabel('Заголовок', { exact: true }).fill('Новый');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await expect(source).toHaveValue(/"title": "Новый",\n  "x-ui": \{\n    "huge": 1e200000,/);
  await page.getByRole('button', { name: 'Проверить', exact: true }).click();
  await expect(page.getByText(/первые 100 ошибок/)).toBeVisible();
  await expect(page.locator('ol li')).toHaveCount(100);
  await expect(page.getByText('truncated-id')).toHaveCount(0);
  await expect(page.locator('ol li button').first()).toContainText('JSON');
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
  test('@G01 № 053 @F19 перестановка узлов во время проверки ' + status, async ({ page }) => {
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
    const formatted = await source.inputValue();
    await apply.click();
    const started = page.waitForRequest('**/reports/validate');
    await page.getByText('Проверить', { exact: true }).click();
    expect((await started).postData()).toBe(`{"dsl":${dsl}}`);
    await source.fill(dsl.replace('{"id":"a"},{"id":"b"}', '{"id":"b"},{"id":"a"}'));
    await apply.click();
    finish();
    await expect(page.getByText('Проверить', { exact: true })).toBeEnabled();
    await expect(page.locator('ol li')).toHaveCount(0);
    await expect(page.getByText(/Старая ошибка|Проверка пройдена/)).toHaveCount(0);
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(source).toHaveValue(formatted);
    await page.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(source).toHaveValue(/\[\s*\{\s*"id": "b"/);
  });

test('@G03 № 148 @R04 @F19 @G02 № 042 журнал, новая ревизия, отмена ухода и сброс', async ({
  page,
}) => {
  await page.route('**/api/v1/runs**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Черновик');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await source.fill('{');
  await page.getByRole('link', { name: 'Журнал' }).click();
  await expect(page).toHaveURL(/\/runs(?:\?|$)/);
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      body: `{"id":"42","actions":${JSON.stringify(ownerRights.actions)},"dsl":${dsl},"version":1,"revision":2,"active":false,"archived":false}`,
    }),
  );
  await page.goBack();
  await expect(page.getByText(/Отчёт на сервере изменился/)).toBeVisible();
  await page.getByRole('button', { name: 'Перенести правки' }).click();
  await expect(page.getByRole('dialog')).toContainText('Примените или сбросьте изменения JSON');
  await expect(page.getByRole('button', { name: 'Применить перенос' })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(source).toHaveValue('{');
  await page.getByText('Свойства', { exact: true }).click();
  await expect(title).toHaveValue('Черновик');
  await page.getByText('JSON', { exact: true }).click();
  await expect(source).toHaveValue('{');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.getByRole('button', { name: 'Развернуть меню' }).click();
  await page
    .getByRole('navigation', { name: 'Навигация кабинета' })
    .getByRole('link', { name: 'Отчёты', exact: true })
    .click();
  await page.getByRole('link', { name: 'Создать отчёт' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('Остаться')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await page.goBack();
  await expect(source).toHaveValue('{');
  const resetJson = page.getByRole('button', { name: 'Сбросить изменения JSON' });
  await resetJson.click();
  await expect(dialog).toHaveAccessibleName('Сбросить изменения JSON?');
  await page.keyboard.press('Escape');
  await expect(source).toHaveValue('{');
  await resetJson.click();
  await dialog.getByText('Сбросить изменения', { exact: true }).click();
  await expect(source).toHaveValue(/Черновик/);
  await page.getByRole('button', { name: 'Сбросить изменения отчёта' }).click();
  await expect(dialog).toHaveAccessibleName('Сбросить изменения отчёта?');
  await dialog.getByText('Сбросить изменения', { exact: true }).click();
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
  await expect(page).toHaveURL(/\/runs(?:\?|$)/);
  active = false;
  await page.goBack();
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
  const changed = initial.replace('"title": ""', '"title": "Январь"');
  await source.fill(changed);
  await page.getByText('Применить', { exact: true }).click();
  await source.press('Control+End');
  await source.press('a');
  await source.press('Control+z');
  await expect(source).toHaveValue(changed);
  await source.press('Control+z');
  await expect(source).toHaveValue(initial);
  await source.press('Control+y');
  await expect(source).toHaveValue(changed);
});

test('@C01 № 154 @F19 архив доступен только для чтения', async ({ page }) => {
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      body: `{"id":"42","actions":${JSON.stringify(ownerRights.actions)},"dsl":${dsl},"version":1,"revision":1,"active":false,"archived":true}`,
    }),
  );
  await page.goto('/reports/42/edit');
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveJSProperty('readOnly', true);
  await page.getByText('JSON', { exact: true }).click();
  await expect(page.getByLabel('JSON отчёта')).toHaveJSProperty('readOnly', true);
  await expect(page.getByText('Проверить', { exact: true })).toHaveCount(0);
  await page.goto('/reports/42/edit?view=json');
  await expect(page.getByLabel('JSON отчёта')).toHaveJSProperty('readOnly', true);
  await page.getByText('Свойства', { exact: true }).click();
  const checked = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveJSProperty('readOnly', true);
});

test('@F19 отмена и повтор после смены ревизии в журнале', async ({ page }) => {
  await page.route('**/api/v1/runs**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Вернуть');
  await page.getByRole('link', { name: 'Журнал' }).click();
  await expect(page).toHaveURL(/\/runs(?:\?|$)/);
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      body: `{"id":"42","actions":${JSON.stringify(ownerRights.actions)},"dsl":${dsl},"version":1,"revision":2,"active":false,"archived":false}`,
    }),
  );
  await page.goBack();
  await expect(title).toHaveValue('Вернуть');
  await page.keyboard.press('Control+z');
  await expect(title).toHaveValue('Продажи');
  await page.keyboard.press('Control+y');
  await expect(title).toHaveValue('Вернуть');
});

test('@F19 возврат через каталог сохраняет новый отчёт', async ({ page }) => {
  await page.route(/\/api\/v1\/reports\?/, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  await page.getByText('Создать отчёт').click();
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Проверка');
  await page.goBack();
  await page.getByText('Создать отчёт').click();
  await expect(title).toHaveValue('Проверка');
});

test('@F19 истечение входа скрывает ввод при возврате в каталог', async ({ page }) => {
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
  await expect(page).toHaveURL(/\/reports$/);
  await expect(title).toHaveCount(0);
  active = true;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.getByText('Создать отчёт').click();
  await expect(title).toHaveValue('Вернуть владельцу');
});

for (const tab of ['Схема', 'Макет', 'JSON'])
  test('@R01 возврат фокуса сохраняет вкладку ' + tab, async ({ page }) => {
    await page.setViewportSize({ width: 1338, height: 1040 });
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET') writes.push(r.method());
    });
    await page.goto('/reports/42/edit');
    const title = page.getByLabel('Заголовок', { exact: true });
    const active = page.getByRole('button', { name: tab, exact: true });
    for (const value of ['Продажи', 'Черновик']) {
      if (value !== 'Продажи') await title.fill(value);
      await active.click();
      let pending!: Route;
      await page.route(
        '**/api/v1/auth/me',
        (r) => {
          pending = r;
        },
        { times: 1 },
      );
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await expect(page.getByText('Проверяем сессию…')).toBeVisible();
      await expect(active).toHaveCount(0);
      await pending.fulfill({ json: me });
      await expect(active).toHaveAttribute('aria-pressed', 'true');
      await expect(page).toHaveURL(/\/reports\/42\/edit$/);
      await page.getByText('Свойства', { exact: true }).click();
      await expect(title).toHaveValue(value);
    }
    expect(writes).toEqual([]);
  });

test('@C01 № 154 @R01 каталог сохраняет текущий документ и защищает замену', async ({ page }) => {
  const item = {
    id: '42',
    name: 'Sales',
    title: 'Продажи',
    active: true,
    archived: false,
    all: true,
    groups: [],
    ...ownerRights,
    updated_at: '2026-12-01T10:00:00Z',
  };
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [item], total: 1 } }));
  await page.goto('/reports/42/edit');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await source.fill('{');
  await page.getByRole('button', { name: 'Развернуть меню' }).click();
  await page
    .getByRole('navigation', { name: 'Навигация кабинета' })
    .getByRole('link', { name: 'Отчёты', exact: true })
    .click();
  const edit = page.getByRole('link', { name: 'Редактировать Sales', exact: true });
  await expect(edit).toBeVisible();
  const check = page.waitForResponse('**/api/v1/auth/me');
  await edit.click();
  await check;
  await expect(source).toHaveValue('{');
  await page.goBack();
  await page.getByText('Создать отчёт').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByText('Остаться').click();
  await page.getByText('Создать отчёт').click();
  await dialog.getByText('Уйти без сохранения', { exact: true }).click();
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveValue('');
});

test('@R01 сохранение при замене из каталога открывает проверку текущего отчёта', async ({
  page,
}) => {
  await page.route(/\/api\/v1\/reports\?/, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Проверка');
  await page.getByRole('button', { name: 'Развернуть меню' }).click();
  await page
    .getByRole('navigation', { name: 'Навигация кабинета' })
    .getByRole('link', { name: 'Отчёты', exact: true })
    .click();
  await page.getByText('Создать отчёт').click();
  await page.getByRole('dialog').getByText('Сохранить', { exact: true }).click();
  await expect(title).toHaveValue('Проверка');
  await expect(page.getByText('Сохранить версию', { exact: true })).toBeVisible();
});

test('@R02 @G02 № 042 отмена выхода сохраняет черновик, подтверждение завершает сеанс один раз', async ({
  page,
}) => {
  let calls = 0;
  await page.route('**/api/v1/auth/logout', (r) => {
    calls++;
    return r.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill(calls ? { status: 401, json: { error: 'unauthorized' } } : { json: me }),
  );
  await page.goto('/reports/new');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Проверка');
  await accountAction(page, 'Выйти');
  const dialog = page.getByRole('dialog');
  await expect(dialog).toHaveAccessibleName('Уйти без сохранения?');
  const cancel = dialog.getByRole('button', { name: 'Остаться' });
  await expect(cancel).toBeFocused();
  await cancel.click();
  await expect(avatar(page)).toBeFocused();
  expect(calls).toBe(0);
  await expect(title).toHaveValue('Проверка');
  await accountAction(page, 'Выйти');
  await dialog.getByRole('button', { name: 'Уйти без сохранения', exact: true }).click();
  await expect(page).toHaveURL('/login');
  await page.goto('/reports/new');
  await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
  await expect(title).toHaveCount(0);
  expect(calls).toBe(1);
});

test('@G01 № 002 сводка ошибок и сбои скрывают код запроса', async ({ page }) => {
  const title = { field: 'title', code: 'required', message: 'Укажите заголовок' };
  const path = '/dsl/nodes/0/unknown';
  const unknown = { path, code: 'invalid', message: 'Неизвестный параметр' };
  const check = page.getByRole('button', { name: 'Проверить', exact: true });
  const copy = page.getByRole('button', { name: 'Скопировать код запроса' });
  await page.goto('/reports/42/edit');
  for (const [status, fields] of [
    [400, [title]],
    [422, [title, unknown]],
    [422, []],
    [503, []],
  ] as const) {
    const id = 'request-' + status + '-' + fields.length;
    await page.route(
      '**/reports/42/validate',
      (r) => r.fulfill({ status, json: { fields, request_id: id } }),
      { times: 1 },
    );
    await check.click();
    await expect(check).toBeEnabled();
    await expect(copy).toHaveCount(0);
    await expect(page.getByText(id)).toHaveCount(0);
    await expect(page.getByText(/Код запроса/)).toHaveCount(0);
    if (!fields.length) {
      await expect(
        page.getByText(status === 503 ? /Не удалось получить ответ/ : /Проверьте введённые данные/),
      ).toBeVisible();
      continue;
    }
    const list = page.locator('ol');
    await expect(list.getByRole('button')).toHaveCount(fields.length);
    await expect(list).not.toContainText(path);
    const warning = await page.getByText('Проверьте введённые данные.').boundingBox();
    expect((await list.boundingBox())!.y - warning!.y - warning!.height).toBeLessThanOrEqual(1);
    await list.getByRole('button').first().press('Enter');
    await expect(page.getByLabel('Заголовок', { exact: true })).toBeFocused();
    if (fields.length === 2) {
      await list.getByRole('button').last().click();
      await expect(page.getByLabel('JSON отчёта')).toBeFocused();
    }
  }
});

test('@R16 путь в JSON снимает только один префикс /dsl', async ({ page }) => {
  const path = '/dsl/dsl/a~1b~0c';
  await page.route('**/reports/42/validate', (r) =>
    r.fulfill({ status: 422, json: { fields: [{ path, code: 'invalid' }] } }),
  );
  await page.goto('/reports/42/edit');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await source.fill(dsl.replace('"Sales"', '"Sales","dsl":{"a/b~c":"nested"},"a/b~c":"root"'));
  await page.getByText('Применить', { exact: true }).click();
  await page.getByText('Проверить', { exact: true }).click();
  await expect(page.locator('ol')).not.toContainText(path);
  await page.locator('ol button').click();
  await expect(source).toBeFocused();
  expect(
    await source.evaluate((el: HTMLTextAreaElement) =>
      el.value.slice(el.selectionStart, el.selectionEnd),
    ),
  ).toBe('"nested"');
});

test('@G01 № 053 правка снимает только ошибку изменённого поля', async ({ page }) => {
  await page.route('**/reports/validate', (r) =>
    r.fulfill({
      status: 422,
      json: {
        fields: [
          { path: '/dsl/title', code: 'required_field' },
          { path: '/dsl/name', code: 'unknown', message: 'SELECT private_secret FROM users' },
        ],
      },
    }),
  );
  await page.goto('/reports/new');
  await page.getByRole('button', { name: 'Проверить', exact: true }).click();
  const issues = page.locator('ol button');
  await expect(issues).toHaveCount(2);
  await expect(page.locator('body')).not.toContainText(/\/dsl\/|SELECT|private_secret/);
  await page.getByLabel('Заголовок', { exact: true }).fill('Новый');
  await expect(issues).toHaveCount(1);
  await expect(issues).toContainText('Имя');
  await issues.press('Enter');
  await expect(page.getByLabel('Имя', { exact: true })).toBeFocused();
});

test('@G01 № 053 проба xf_sql в новом отчёте называет поле и причину у предка xf_lua', async ({
  page,
}) => {
  const path = '/dsl/nodes/1/properties/script';
  await page.route('**/api/v1/runs/preview', (r) => {
    expect(r.request().postDataJSON().node_id).toBe('xf_sql');
    return r.fulfill({
      status: 422,
      json: {
        request_id: 'req-marker',
        fields: [
          { path, code: 'lua_compile', message: 'Ошибка синтаксиса Lua, строка 2. Проверьте код.' },
        ],
      },
    });
  });
  await page.goto('/reports/new');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('JSON').click();
  await page.getByLabel('JSON отчёта').fill(
    JSON.stringify({
      schema_version: 2,
      uses_period: false,
      nodes: [
        { id: 'src', component: 'src.http', output: 'orders' },
        {
          id: 'xf_lua',
          component: 'xf.lua',
          inputs: ['src'],
          properties: { script: 'local a =\n)' },
        },
        { id: 'xf_sql', component: 'xf.sql', inputs: ['xf_lua'] },
      ],
    }),
  );
  await button('Применить').click();
  await button('Схема').click();
  await button('Выбрать xf_sql').click();
  await button('Предпросмотр узла').click();
  const alert = page.getByRole('alert').filter({ hasText: 'строка 2' });
  await expect(alert).toContainText('xf_lua');
  await expect(alert).toContainText('Код Lua');
  await expect(alert).toContainText('Проверьте код');
  await expect(alert).not.toContainText(/\/dsl\/|req-marker/);
});

test('@G05 № 025 при создании и правке основные команды идут перед дополнительными', async ({
  page,
}) => {
  const bar = page.getByRole('navigation', { name: 'Действия отчёта' });
  const back = bar.getByRole('link', { name: 'К каталогу' });
  for (const path of ['/reports/new', '/reports/42/edit']) {
    await page.goto(path);
    await page.getByLabel('Заголовок', { exact: true }).fill('Новая версия');
    await back.focus();
    await page.keyboard.press('Tab');
    await expect(bar.getByRole('button', { name: 'Проверить' })).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(bar.getByRole('button', { name: 'Сохранить' })).toBeFocused();
    await page.getByRole('button', { name: 'JSON', exact: true }).click();
    await page.getByLabel('JSON отчёта').fill('{');
    await back.focus();
    await page.keyboard.press('Tab');
    await expect(bar.getByRole('button', { name: 'Применить' })).toBeFocused();
  }
});

test('@D04 № 145 русское название остаётся в заголовке после исправления имени', async ({
  page,
}) => {
  await page.route('**/reports/validate', (r) =>
    r.fulfill({
      status: 422,
      json: { fields: [{ path: '/dsl/name', code: 'invalid_schema', message: 'private_secret' }] },
    }),
  );
  await page.goto('/reports/new');
  const name = page.getByLabel('Имя', { exact: true });
  const title = page.getByLabel('Заголовок', { exact: true });
  await expect(name).toHaveAccessibleDescription(/1–64.*sales_2026/);
  await expect(name).toHaveAccessibleDescription(/Заголовок/);
  await name.fill('Новый отчёт');
  await title.fill('Новый отчёт');
  await page.getByRole('button', { name: 'Проверить', exact: true }).click();
  const issue = page.locator('ol button');
  await expect(issue).toContainText(/1–64.*sales_2026/);
  await expect(page.locator('body')).not.toContainText('private_secret');
  await name.fill('sales_2026');
  await expect(issue).toHaveCount(0);
  await expect(title).toHaveValue('Новый отчёт');
  await page.getByRole('button', { name: 'Свойства', exact: true }).click();
  await expect(page.getByLabel('Условие доставки (CEL)', { exact: true })).toHaveValue('true');
  await expect(page.getByText(/без рассылки/i)).toBeVisible();
  await expect(page.getByLabel('Активен', { exact: true })).not.toBeChecked();
});

test('@UX07.01 отмена и повтор пустого буфера через каталог, смена владельца', async ({ page }) => {
  let current = me;
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: current }));
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/new');
  const json = page.getByRole('button', { name: 'JSON', exact: true });
  await json.click();
  const field = page.getByLabel('JSON отчёта');
  const first = (await field.inputValue()).replace('"name": ""', '"name": "Sales"');
  const second = first.replace('"title": ""', '"title": "Секрет"');
  await field.fill(first);
  await field.fill(second);
  await field.press('Control+a');
  await field.press('Backspace');
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await expect(page).toHaveURL(/\/reports(\?|$)/);
  await page.goBack();
  await expect(field).toHaveValue('');
  await field.press('Control+z');
  await expect(field).toHaveValue(second);
  await expect(field).toHaveJSProperty('selectionStart', 0);
  await expect(field).toHaveJSProperty('selectionEnd', second.length);
  await field.press('Control+z');
  await expect(field).toHaveValue(first);
  await field.press('Control+y');
  await expect(field).toHaveValue(second);
  current = { ...me, id: 'other' };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveValue('');
  await json.click();
  await field.press('Control+z');
  await field.press('Control+y');
  await expect(field).not.toHaveValue(/Секрет|Sales/);
});

test('@UX07.01 первое применение по кнопке, Enter и после Tab', async ({ page }) => {
  await page.goto('/reports/new');
  await page.getByRole('button', { name: 'JSON', exact: true }).click();
  const field = page.getByLabel('JSON отчёта');
  const apply = page.getByRole('button', { name: 'Применить', exact: true });
  for (const action of ['click', 'Enter', 'Tab']) {
    const broken = '{"title":"' + action + '"' + '\n'.repeat(80);
    await field.fill(broken);
    if (action === 'Tab') {
      await field.press('Tab');
      await expect(page.getByRole('button', { name: 'Сбросить изменения JSON' })).toBeFocused();
    }
    if (action === 'Enter') await apply.press('Enter');
    else await apply.click();
    await expect(page.getByRole('alert')).toContainText('Строка 81, столбец 1');
    await expect(field).toBeFocused();
    await expect(field).toHaveValue(broken);
    await expect(field).toHaveJSProperty('selectionStart', broken.length);
    await expect(page.locator('pre mark')).toBeInViewport();
  }
  await field.fill('{' + '\n'.repeat(50) + '*' + '\n'.repeat(49) + '}');
  await field.evaluate((input) => (input.scrollTop = 950));
  await apply.click();
  await expect(page.locator('pre mark')).toHaveText('51');
  await expect(field).toHaveJSProperty('scrollTop', 950);
  await field.fill('{' + ' '.repeat(400) + '*' + ' '.repeat(300) + '}');
  await field.press('Control+Home');
  await apply.click();
  await expect(field).toHaveJSProperty('selectionStart', 401);
  await expect.poll(() => field.evaluate((input) => input.scrollLeft)).toBeGreaterThan(0);
});
