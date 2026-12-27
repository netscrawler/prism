import { expect, type Page } from '@playwright/test';

export const id = '00000000-0000-4000-8000-000000000002';
export const api = '/api/v1/scripts';

export async function session(page: Page, role = 'editor', zone = 'Europe/Moscow') {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id,
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role,
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        csrf_token: 'csrf',
        report_timezone: zone,
      },
    }),
  );
}

export const analysis = '**/api/v1/editor/lua';

export async function mockLuaAnalysis({ page }: { page: Page }) {
  await page.route(analysis, (r) => r.fulfill({ json: { from: 0, to: 0, items: [] } }));
}

export async function editLua(page: Page, label: string) {
  const draft = 'if inputs then\nif params then\nreturn {}\nend\nend';
  const formatted = 'if inputs then\n  if params then\n    return {}\n  end\nend';
  const prefix = '-- приватный 🐈\nreturn string.';
  const requests: string[] = [];
  page.on('console', (message) => expect(message.text()).not.toContain('приватный'));
  page.on('request', (r) => {
    if (r.method() === 'POST' || r.url().includes(encodeURIComponent('приватный')))
      requests.push(r.url());
  });
  await page.route(analysis, (route) => {
    const req = route.request();
    expect(req.headers()['x-csrf-token']).toBe('csrf');
    const { code, cursor, format } = req.postDataJSON();
    const items =
      code === prefix + 'up' && cursor === code.length ? [{ label: 'upper', insert: 'upper' }] : [];
    const diagnostic = code.endsWith(')') ? { line: 2, message: 'Ошибка синтаксиса' } : undefined;
    return route.fulfill({
      json: {
        from: prefix.length,
        to: code.length,
        items,
        diagnostic,
        formatted: format && code === draft ? formatted : undefined,
      },
    });
  });
  const expand = page.getByRole('button', { name: 'Развернуть ' + label, exact: true });
  for (const expanded of [false, true]) {
    if (expanded) await expand.click();
    const scope = expanded ? page.getByRole('dialog') : page;
    const field = scope.getByLabel(label, { exact: true });
    await field.fill(draft);
    await scope.getByRole('button', { name: 'Форматировать' }).press('Enter');
    await expect(field).toHaveValue(formatted);
    await field.press('Control+z');
    await expect(field).toHaveValue(draft);
    await field.fill(prefix + 'up');
    const option = scope.getByRole('option', { name: 'upper' });
    await expect(option).toBeVisible();
    if (expanded) {
      await field.press('Escape');
      await expect(option).toHaveCount(0);
      await expect(field).toBeFocused();
      await field.press('Backspace');
      await field.press('p');
      await option.click();
    } else {
      await field.press('ArrowDown');
      await field.press('Enter');
    }
    await expect(field).toHaveValue(prefix + 'upper');
    await field.press('Control+z');
    await expect(field).toHaveValue(prefix + 'up');
    await field.fill(prefix + ')');
    await expect(scope.getByText('Строка 2: Ошибка синтаксиса')).toBeVisible();
    await expect(scope.locator('[data-error=true]')).toHaveText('2');
    await expect(field).toBeFocused();
    await field.fill('return 42');
    await expect(scope.getByText(/Ошибка синтаксиса/)).toHaveCount(0);
    await expect(scope.locator('[data-error=true]')).toHaveCount(0);
  }
  await page.getByRole('button', { name: 'Свернуть', exact: true }).click();
  await expect(page.locator('dialog')).toHaveCount(0);
  await expect(expand).toBeFocused();
  await expect(page.getByLabel(label, { exact: true })).toHaveValue('return 42');
  expect(new Set(requests)).toEqual(new Set([new URL('/api/v1/editor/lua', page.url()).href]));
  expect(
    await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, history.state])),
  ).not.toContain('приватный');
}
