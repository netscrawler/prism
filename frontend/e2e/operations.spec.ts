import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const time = '2026-01-02T03:04:05.000Z';
const event = {
  id: 1,
  created_at: time,
  actor_id: null,
  actor_login: '',
  actor_ip: null,
  method: 'system',
  action: 'cron.apply',
  object_type: 'cron',
  object_key: 'x+y',
  result: 'success',
  details: { revision: 42 },
  request_id: 'trace-42',
};

test('@F42 журнал сохраняет точные фильтры, границы UTC и страницу при раскрытии', async ({
  page,
}) => {
  await session(page, 'admin');
  const queries: Record<string, string>[] = [];
  await page.route('**/api/v1/audit?*', (r) => {
    const params = Object.fromEntries(new URL(r.request().url()).searchParams);
    queries.push(params);
    const row = params.actor_id
      ? { ...event, actor_id: id, actor_login: 'old-login', method: 'session' }
      : event;
    return r.fulfill({ json: { items: [row], total: 51 } });
  });
  await page.goto('/audit');
  const details = page.getByRole('button', { name: /Подробности/ });
  await expect(details).toBeVisible();
  await details.press('Enter');
  await expect(page.getByText('trace-42')).toBeVisible();
  await expect(page.getByText('Система', { exact: true }).first()).toBeVisible();
  await expect(page.getByText(/revision.*42/)).toBeVisible();
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect.poll(() => queries.at(-1)?.offset).toBe('50');
  await page.getByLabel('ID исполнителя').fill(id);
  await page.getByLabel('Действие', { exact: true }).fill('cron.apply');
  await page.getByLabel('Тип объекта').fill('cron');
  await page.getByLabel('Ключ объекта').fill('x+y');
  await page.getByLabel(/От включительно/).fill('2026-01-02T03:04:05');
  await page.getByLabel(/До исключительно/).fill('2026-01-02T03:04:06');
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByText('old-login').first()).toBeVisible();
  expect(queries.at(-1)).toEqual({
    actor_id: id,
    action: 'cron.apply',
    object_type: 'cron',
    object_id: 'x+y',
    from: time,
    to: '2026-01-02T03:04:06.000Z',
    limit: '50',
    offset: '0',
  });
  await details.click();
  await expect(page.getByText(id)).toBeVisible();
  await expect(page.getByLabel('Ключ объекта')).toHaveValue('x+y');
  expect(page.url()).toMatch(/\/audit$/);
});

const status = {
  build_version: 'test-build',
  time,
  database: { available: true },
  schema: { version: 26 },
  ldap: { configured: false, last_success: null, last_error_code: null },
  worker: { ready: true },
  queue: { length: 0 },
  scheduler: {
    desired_revision: 9,
    applied_revision: 8,
    state: 'pending',
    lag_seconds: 12,
    last_error_code: null,
  },
  artifacts: { used_bytes: null, last_cleanup: null },
  connections: { source: 'db', count: null, error_code: 'timeout' },
  cleanup: { runs: { finished_at: time, error_code: 'cleanup_failed' } },
  dsn: 'private-host',
};

test('@F42 диагностика различает сбой, отключение, задержку и устаревшие сведения', async ({
  page,
}) => {
  await session(page, 'admin');
  let offline = false;
  await page.route('**/api/v1/system/status', (r) =>
    offline ? r.abort() : r.fulfill({ json: status }),
  );
  await page.goto('/system');
  await expect(page.getByText('test-build')).toBeVisible();
  await expect(page.getByText(/Отключён/)).toBeVisible();
  await expect(page.getByText('12 с', { exact: true })).toBeVisible();
  await expect(page.getByText(/Ошибка очистки/)).toBeVisible();
  await expect(page.getByText(/private-host/)).toHaveCount(0);
  const refresh = page.getByRole('button', { name: 'Обновить' });
  offline = true;
  await page.context().setOffline(true);
  await refresh.click();
  await expect(page.getByText(/Сведения устарели/)).toBeVisible();
  await expect(page.getByText('test-build')).toBeVisible();
  offline = false;
  await page.context().setOffline(false);
  await refresh.click();
  await expect(page.getByText(/Сведения устарели/)).toHaveCount(0);
});

for (const role of ['editor', 'viewer']) {
  test('@F42 нет доступа к аудиту и диагностике для ' + role, async ({ page }) => {
    await session(page, role);
    const reads: string[] = [];
    page.on('request', (req) => {
      if (/\/api\/v1\/(audit|system)/.test(req.url())) reads.push(req.url());
    });
    await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    for (const path of ['/audit', '/system']) {
      await page.goto(path);
      await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
      await expect(page.locator('a[href="/audit"], a[href="/system"]')).toHaveCount(0);
    }
    expect(reads).toEqual([]);
  });
}

test('@F42 фильтры проверяют UUID и интервал, пустой поиск можно сбросить', async ({ page }) => {
  await session(page, 'admin');
  let reads = 0;
  await page.route('**/api/v1/audit?*', (r) => {
    reads++;
    const key = new URL(r.request().url()).searchParams.get('object_id');
    if (key) expect(key).toBe('  x+y  ');
    return r.fulfill({ json: { items: [], total: 0 } });
  });
  await page.goto('/audit');
  await expect(page.getByText('Событий пока нет.')).toBeVisible();
  await page.setViewportSize({ width: 360, height: 800 });
  const toggle = page.getByRole('button', { name: 'Фильтры' });
  await toggle.click();
  const actor = page.getByLabel('ID исполнителя');
  const key = page.getByLabel('Ключ объекта');
  const submit = page.getByRole('button', { name: 'Применить' });
  await actor.fill('oops');
  await toggle.click();
  await expect(actor).toBeHidden();
  await toggle.click();
  await expect(actor).toHaveValue('oops');
  await key.fill('  x+y  ');
  await submit.click();
  await expect(page.getByRole('alert')).toContainText('UUID');
  await expect(actor).toBeFocused();
  await actor.fill('');
  await page.getByLabel(/От включительно/).fill('2026-01-02T03:04:05');
  const until = page.getByLabel(/До исключительно/);
  await until.fill('2026-01-02T03:04:05');
  await submit.click();
  await expect(page.getByRole('alert')).toContainText('Конец интервала');
  await expect(until).toBeFocused();
  expect(reads).toBe(1);
  await until.fill('');
  await submit.click();
  await expect(page.getByText(/Совпадений нет/)).toBeVisible();
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(page.getByText('Событий пока нет.')).toBeVisible();
  await expect(key).toHaveValue('');
});

test('@F42 первичный сбой и отказ в доступе не показывают снимок системы', async ({ page }) => {
  await session(page, 'admin');
  let code = 503;
  await page.route('**/api/v1/system/status', (r) =>
    code === 200
      ? r.fulfill({ json: status })
      : r.fulfill({
          status: code,
          json: { request_id: 'diagnostic-' + code, message: 'private-host' },
        }),
  );
  await page.goto('/system');
  await expect(page.getByText('diagnostic-503')).toBeVisible();
  await expect(
    page.getByText(/private-host|Последнее успешное чтение|Сведения устарели/),
  ).toHaveCount(0);
  const refresh = page.getByRole('button', { name: 'Обновить' });
  code = 200;
  await refresh.click();
  await expect(page.getByText('test-build')).toBeVisible();
  await expect(page.getByText('0', { exact: true })).toBeVisible();
  await expect(page.getByText('Нет измерения')).toBeVisible();
  await expect(page.getByText('Превышено время ожидания')).toBeVisible();
  await page.route('**/api/v1/system/status', (r) => r.fulfill({ json: {} }), { times: 1 });
  await refresh.click();
  await expect(page.getByText(/Сведения устарели/)).toBeVisible();
  await expect(page.getByText('test-build')).toBeVisible();
  code = 403;
  await refresh.click();
  await expect(page.getByText('diagnostic-403').first()).toBeVisible();
  await expect(
    page.getByText(/test-build|Последнее успешное чтение|Сведения устарели/),
  ).toHaveCount(0);
});

test('@F42 поздний ответ аудита не возвращает данные после смены роли', async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  let pending: import('@playwright/test').Route | undefined;
  await page.route('**/api/v1/audit?*', (r) => {
    pending = r;
  });
  await page.goto('/audit');
  await expect.poll(() => !!pending).toBe(true);
  await session(page, 'viewer');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await pending!.fulfill({ json: { items: [event], total: 1 } });
  await expect(page.getByText(/cron.apply|Журнал аудита/)).toHaveCount(0);
});
