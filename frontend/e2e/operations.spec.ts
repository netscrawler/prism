import { expect, test } from '@playwright/test';
import { accountAction, accountLink } from './account-menu';
import { colors, expectIndicator } from './indicator';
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
  details: { revision: 42, nested: [{ request_id: 'trace-nested' }] },
  request_id: 'trace-42',
};

const options = {
  actors: [
    { id, login: 'anna', name: 'Анна Волкова', method: 'session' },
    { id: null, login: '', name: '', method: 'system' },
    {
      id: '00000000-0000-4000-8000-000000000003',
      login: 'anya',
      name: 'Анна Волкова',
      method: 'token',
    },
    { id: null, login: 'old-login', name: '', method: 'session' },
  ],
  actions: ['cron.apply', 'report.update'],
  object_types: ['cron', 'report'],
  objects: [
    { type: 'cron', key: 'x+y', name: 'Продажи' },
    { type: 'report', key: '  x+y  ', name: 'Продажи' },
    { type: 'report', key: 'historical-report', name: '' },
    { type: 'report', key: ' historical-report ', name: '' },
    { type: 'report', key: '', name: '' },
  ],
};

test.use({ timezoneId: 'Europe/Moscow' });

test('@G01 № 002 @F42 @R13 журнал сохраняет точные фильтры, границы UTC и страницу при раскрытии', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.clock.setFixedTime(new Date(time));
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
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
  await expect(page.getByText('Система', { exact: true }).first()).toBeVisible();
  await expect(page.getByText(/revision.*42/)).toBeVisible();
  await expect(page.locator('body')).not.toContainText(/trace-42|trace-nested|request_id/);
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect.poll(() => queries.at(-1)?.offset).toBe('50');
  for (const [label, search] of [
    ['Исполнители', 'anna'],
    ['Действия', 'применение'],
    ['Типы объектов', 'расписание'],
    ['Объекты', 'расписание'],
  ] as const) {
    const field = page.getByLabel(label, { exact: true });
    await field.fill(search);
    await expect(page.getByRole('option')).toHaveCount(1);
    await field.press('ArrowDown');
    await field.press('Enter');
  }
  const period = page.getByRole('button', { name: 'Период, UTC' });
  await period.click();
  await page.getByRole('button', { name: '2 января 2026', exact: true }).click();
  await page.getByRole('button', { name: '2 января 2026', exact: true }).click();
  await page.getByLabel('Время начала').fill('03:04:05');
  await page.getByLabel('Время окончания').fill('03:04:06');
  await page.getByRole('button', { name: 'Готово' }).click();
  await expect(period).toBeFocused();
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByText('old-login').first()).toBeVisible();
  expect(queries.at(-1)).toEqual({
    actor_id: id,
    action: 'cron.apply',
    object_type: 'cron',
    object_ref: '["cron","x+y"]',
    from: time,
    to: '2026-01-02T03:04:06.000Z',
    limit: '50',
    offset: '0',
  });
  await details.click();
  await expect(page.getByText(id)).toBeVisible();
  await expect(page.getByRole('button', { name: /Убрать Продажи/ })).toBeVisible();
  await details.press('Escape');
  await expect(details).toBeFocused();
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
  cleanup: {
    audit: { finished_at: time },
    runs: { finished_at: time, error_code: 'cleanup_failed' },
  },
  dsn: 'private-host',
};

for (const [theme, color] of Object.entries(colors)) {
  test(
    '@F42 диагностика различает сбой, отключение, задержку и устаревшие сведения ' + theme,
    async ({ page }) => {
      await session(page, 'admin');
      let offline = false;
      let snapshot: unknown = status;
      await page.route('**/api/v1/system/status', (r) =>
        offline ? r.abort() : r.fulfill({ json: snapshot }),
      );
      await page.route(
        '**/api/v1/system/status',
        (r) => r.fulfill({ status: 503, json: { request_id: 'first-error' } }),
        { times: 1 },
      );
      await page.goto('/system');
      if (theme === 'light') await accountAction(page, 'Светлая');
      const alert = page.getByRole('alert');
      await expect(alert).toContainText('Не удалось получить ответ');
      await expect(page.locator('body')).not.toContainText('first-error');
      await expect(alert.locator('svg.lucide-circle-alert')).toHaveCSS('color', color.bad);
      const refresh = page.getByRole('button', { name: 'Обновить' });
      await refresh.click();
      const metrics = page.locator('dl');
      await expectIndicator(metrics, 'Доступна', 'circle-check', color.good);
      await expectIndicator(metrics, 'Отключён', 'circle-minus', color.second);
      await expectIndicator(metrics, 'Превышено время ожидания', 'circle-alert', color.bad);
      await expectIndicator(metrics, 'Нет измерения', 'circle-minus', color.second);
      await expectIndicator(metrics, 'Нет данных', 'circle-minus', color.second);
      await expectIndicator(metrics, 'Готов', 'circle-check', color.good);
      await expectIndicator(metrics, 'Ожидание применения', 'clock', color.warn);
      await expect(page.getByText('0', { exact: true })).toBeVisible();
      await expect(page.getByText('12 с', { exact: true })).toBeVisible();
      await expect(page.getByText(/private-host/)).toHaveCount(0);
      const rows = page.locator('tbody tr');
      await expect(rows).toHaveCount(10);
      for (const row of await rows.all()) {
        const name = await row.locator('td').first().innerText();
        if (name === 'Аудит') await expectIndicator(row, 'Успешно', 'circle-check', color.good);
        else if (name === 'Запуски')
          await expectIndicator(row, 'Ошибка очистки', 'circle-alert', color.bad);
        else await expectIndicator(row, 'Нет данных', 'circle-minus', color.second);
      }
      offline = true;
      await page.context().setOffline(true);
      await refresh.click();
      await expect(alert).toContainText('Сведения устарели');
      await expect(alert.locator('svg.lucide-triangle-alert')).toHaveCSS('color', color.warn);
      await expect(page.getByText('test-build')).toBeVisible();
      offline = false;
      snapshot = {
        ...status,
        database: { available: false },
        schema: { version: null, error_code: 'unavailable' },
        ldap: { ...status.ldap, configured: true, last_error_code: 'directory' },
        worker: { ready: false },
        queue: { length: null, error_code: 'unavailable' },
        scheduler: { ...status.scheduler, state: 'error' },
        artifacts: { ...status.artifacts, error_code: 'unavailable' },
      };
      await page.context().setOffline(false);
      await refresh.click();
      await expect(alert).toHaveCount(0);
      await expectIndicator(metrics, 'Недоступна', 'circle-alert', color.bad);
      await expectIndicator(metrics, 'Ошибка каталога (directory)', 'circle-alert', color.bad);
      await expectIndicator(metrics, 'Не готов', 'circle-alert', color.bad);
      await expectIndicator(metrics, 'Ошибка применения', 'circle-alert', color.bad);
      const unavailable = page.getByRole('definition').filter({ hasText: 'Недоступно' });
      await expect(unavailable).toHaveCount(3);
      for (const item of await unavailable.all())
        await expect(item.locator('svg.lucide-circle-alert')).toHaveCSS('color', color.bad);
      snapshot = {
        ...status,
        cleanup: { ...status.cleanup, runs: { finished_at: time } },
        ldap: { ...status.ldap, configured: true },
        scheduler: { ...status.scheduler, state: 'applied', applied_revision: 9, lag_seconds: 0 },
      };
      await refresh.click();
      await expectIndicator(metrics, 'Настроен', 'circle-check', color.good);
      await expectIndicator(
        metrics.getByText(/Последний успех/),
        'Нет данных',
        'circle-minus',
        color.second,
      );
      await expectIndicator(metrics, 'Применено', 'circle-check', color.good);
      await expectIndicator(
        rows.filter({ hasText: 'Запуски' }),
        'Успешно',
        'circle-check',
        color.good,
      );
    },
  );
}

for (const role of ['editor', 'viewer']) {
  test(
    '@G14 @F42 нет доступа к интеграциям, аудиту и диагностике для ' + role,
    async ({ page }) => {
      await session(page, role);
      const reads: string[] = [];
      page.on('request', (req) => {
        if (/\/api\/v1\/(audit|system|integrations)/.test(req.url())) reads.push(req.url());
      });
      await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
      for (const path of ['/audit', '/system', '/integrations']) {
        await page.goto(path);
        await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
        await expect(
          page.locator('a[href="/audit"], a[href="/system"], a[href="/integrations"]'),
        ).toHaveCount(0);
      }
      expect(reads).toEqual([]);
    },
  );
}

test('@G06 № 090 календарь аудита закрывается при уходе поля за экран', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await session(page, 'admin');
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  const items = Array.from({ length: 25 }, (_, i) => ({ ...event, id: i + 1 }));
  await page.route('**/api/v1/audit?*', (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.goto('/audit');
  await expect(page.getByRole('button', { name: /Подробности/ })).toHaveCount(items.length);
  await page.getByRole('button', { name: 'Фильтры' }).click();
  const period = page.getByRole('button', { name: 'Период, UTC' });
  const panel = page.getByRole('dialog');
  const done = panel.getByRole('button', { name: 'Готово' });
  await period.click();
  await expect(period).toHaveAttribute('aria-expanded', 'true');
  await page.setViewportSize({ width: 360, height: 400 });
  await panel.hover();
  await page.mouse.wheel(0, 500);
  await expect.poll(() => panel.evaluate((e) => e.scrollTop)).toBeGreaterThan(0);
  await expect(done).toBeInViewport({ ratio: 1 });
  await page.setViewportSize({ width: 360, height: 800 });
  await page.evaluate(() => window.scrollBy(0, 900));
  await expect(period).not.toBeInViewport();
  await expect(period).toHaveAttribute('aria-expanded', 'false');
  await expect(panel).toBeHidden();
  await expect(period).toBeFocused();
  await expect(period).not.toBeInViewport();
  await period.scrollIntoViewIfNeeded();
  await expect(period).toHaveAttribute('aria-expanded', 'false');
  await expect(panel).toBeHidden();
  await period.press('Enter');
  await expect(panel).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(panel).toBeHidden();
  await expect(period).toBeFocused();
});

test('@G06 № 072 сутки аудита и ручное время на том же дне', async ({ page }) => {
  await session(page, 'admin');
  await page.clock.setFixedTime(new Date('2026-12-22T12:00Z'));
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  const queries: Record<string, string>[] = [];
  await page.route('**/api/v1/audit?*', (r) => {
    queries.push(Object.fromEntries(new URL(r.request().url()).searchParams));
    return r.fulfill({ json: { items: [], total: 0 } });
  });
  await page.goto('/audit');
  await expect(page.getByText('Событий пока нет.')).toBeVisible();
  const period = page.getByRole('button', { name: 'Период, UTC' });
  const day = page.getByRole('button', { name: '22 декабря 2026', exact: true });
  const done = page.getByRole('button', { name: 'Готово' });
  const apply = page.getByRole('button', { name: 'Применить' });
  await period.click();
  await day.click();
  await day.click();
  await done.click();
  expect(queries).toHaveLength(1);
  await apply.click();
  await expect
    .poll(() => queries.at(-1))
    .toMatchObject({
      from: '2026-12-22T00:00:00.000Z',
      to: '2026-12-23T00:00:00.000Z',
    });
  await period.click();
  await page.getByLabel('Время начала').fill('12:00:01');
  await page.getByLabel('Время окончания').fill('12:00:00');
  await expect(done).toBeDisabled();
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('Конец интервала');
  await page.getByLabel('Время окончания').fill('12:00:02');
  await done.click();
  expect(queries).toHaveLength(2);
  await apply.click();
  await expect
    .poll(() => queries.at(-1))
    .toMatchObject({
      from: '2026-12-22T12:00:01.000Z',
      to: '2026-12-22T12:00:02.000Z',
    });
});

test('@G06 № 072 @F42 @R13 фильтры проверяют интервал, пустой поиск можно сбросить', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.clock.setFixedTime(new Date(time));
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  let reads = 0;
  await page.route('**/api/v1/audit?*', (r) => {
    reads++;
    return r.fulfill({ json: { items: [], total: 0 } });
  });
  await page.goto('/audit');
  await expect(page.getByText('Событий пока нет.')).toBeVisible();
  await page.setViewportSize({ width: 360, height: 800 });
  const toggle = page.getByRole('button', { name: 'Фильтры' });
  await toggle.click();
  const actor = page.getByLabel('Исполнители', { exact: true });
  const period = page.getByRole('button', { name: 'Период, UTC' });
  const submit = page.getByRole('button', { name: 'Применить' });
  await actor.fill('oops');
  await toggle.click();
  await expect(actor).toBeHidden();
  await toggle.click();
  await expect(actor).toHaveValue('oops');
  await period.click();
  await page.getByRole('button', { name: '2 января 2026', exact: true }).click();
  await page.getByRole('button', { name: '2 января 2026', exact: true }).click();
  await page.getByLabel('Время окончания').fill('01:00');
  await page.getByLabel('Время окончания').fill('00:00');
  await expect(page.getByRole('button', { name: 'Готово' })).toBeDisabled();
  await page.keyboard.press('Escape');
  await submit.click();
  await expect(page.getByRole('alert')).toContainText('Конец интервала');
  await expect(period).toBeFocused();
  expect(reads).toBe(1);
  await period.click();
  await page.getByRole('button', { name: 'Убрать конец' }).click();
  await page.getByRole('button', { name: 'Готово' }).click();
  await submit.click();
  await expect(page.getByText(/Совпадений нет/)).toBeVisible();
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(page.getByText('Событий пока нет.')).toBeVisible();
  await expect(actor).toHaveValue('');
  await expect(period).toContainText('За всё время');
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
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByText('diagnostic-503')).toHaveCount(0);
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
  await expect(page.getByRole('alert').first()).toBeVisible();
  await expect(page.getByText('diagnostic-403')).toHaveCount(0);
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

test('@R13 по два значения, граница месяца в UTC и снятие на второй странице', async ({ page }) => {
  await session(page, 'admin');
  await page.clock.setFixedTime(new Date(time));
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  const list = '**/api/v1/audit?*';
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    return r.fulfill({
      json: { items: [event], total: params.getAll('action').length === 1 ? 1 : 51 },
    });
  });
  await page.goto('/audit');
  const actors = page.getByLabel('Исполнители', { exact: true });
  await actors.fill('волк');
  const choices = page.getByRole('option');
  await expect(choices).toHaveCount(2);
  expect(new Set(await choices.allTextContents()).size).toBe(2);
  await actors.fill('old-login');
  await expect(choices).toHaveCount(1);
  await actors.fill('anna');
  await choices.click();
  await actors.click();
  await choices.filter({ hasText: /Систем/i }).click();
  const objects = page.getByLabel('Объекты', { exact: true });
  await objects.fill('historical');
  await expect(choices).toHaveCount(2);
  expect(await choices.allInnerTexts()).toEqual([
    'Отчёт · "historical-report"',
    'Отчёт · " historical-report "',
  ]);
  await objects.fill('""');
  await expect(choices).toHaveText('Отчёт · ""');
  await objects.press('Escape');
  for (const label of ['Действия', 'Типы объектов', 'Объекты']) {
    const field = page.getByLabel(label, { exact: true });
    const search = label === 'Объекты' ? 'продаж' : '';
    await field.click();
    await field.fill(search);
    await expect(choices).toHaveCount(2);
    expect(new Set(await choices.allTextContents()).size).toBe(2);
    await choices.first().click();
    await field.click();
    await field.fill(search);
    await choices.click();
  }
  const period = page.getByRole('button', { name: 'Период, UTC' });
  await period.click();
  for (const name of ['31 января 2026', 'Следующий месяц', '1 февраля 2026'])
    await page.getByRole('button', { name, exact: true }).click();
  await page.getByLabel('Время начала').fill('23:59:58');
  await page.getByLabel('Время окончания').fill('00:00:02');
  const done = page.getByRole('button', { name: 'Готово' });
  await done.click();
  await expect(period).toContainText('23:59:58');
  await period.click();
  await expect(page.getByLabel('Время окончания')).toHaveValue('00:00:02');
  await done.click();
  const send = async (name: string) => {
    const request = page.waitForRequest(list);
    await page.getByRole('button', { name, exact: true }).click();
    return new URL((await request).url()).searchParams;
  };
  const query = await send('Применить');
  expect(query.get('actor_id')).toBe(id);
  expect(query.get('actor_ref')).toBe('["system",""]');
  expect(query.getAll('action').sort()).toEqual([...options.actions].sort());
  expect(query.getAll('object_type').sort()).toEqual([...options.object_types].sort());
  expect(query.getAll('object_ref').sort()).toEqual(
    options.objects
      .slice(0, 2)
      .map((o) => JSON.stringify([o.type, o.key]))
      .sort(),
  );
  expect(query.get('from')).toBe('2026-01-31T23:59:58.000Z');
  expect(query.get('to')).toBe('2026-02-01T00:00:02.000Z');
  expect((await send('Далее')).get('offset')).toBe('50');
  await page.getByRole('button', { name: /Убрать .*изменение/i }).click();
  const reduced = await send('Применить');
  expect(reduced.get('offset')).toBe('0');
  expect(reduced.getAll('action')).toEqual(['cron.apply']);
  await expect(page.getByText('Всего: 1', { exact: true })).toBeVisible();
  expect(Object.fromEntries(await send('Сбросить'))).toEqual({ limit: '50', offset: '0' });
  await expect(period).toContainText('За всё время');
  await expect(page.getByRole('button', { name: /^Убрать / })).toHaveCount(0);
  expect(page.url()).toMatch(/\/audit$/);
});

test('@G07 № 089 @R13 после отказа в вариантах скрыты и фильтры, и события', async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/audit?*', (r) => r.fulfill({ json: { items: [event], total: 1 } }));
  let pending: import('@playwright/test').Route | undefined;
  await page.route('**/api/v1/audit/filter-options', (r) => {
    pending = r;
  });
  await page.goto('/audit');
  const actors = page.getByLabel('Исполнители', { exact: true });
  const details = page.getByRole('button', { name: 'Подробности' });
  await expect(details).toBeVisible();
  await actors.click();
  await expect(page.getByRole('status').filter({ hasText: 'Загрузка…' })).toBeVisible();
  await expect.poll(() => !!pending).toBe(true);
  await pending!.fulfill({ status: 500, json: { request_id: 'options-error' } });
  await expect(page.getByRole('button', { name: 'Повторить загрузку фильтров' })).toBeVisible();
  await expect(page.getByText('options-error')).toHaveCount(0);
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  await page.getByRole('button', { name: 'Повторить загрузку фильтров' }).click();
  await actors.fill('anna');
  await page.getByRole('option').click();
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(details).toBeVisible();
  await page.route('**/api/v1/audit/filter-options', (r) =>
    r.fulfill({ status: 403, json: { request_id: 'options-denied' } }),
  );
  await actors.click();
  await expect(page.getByRole('alert').first()).toBeVisible();
  await expect(page.getByText('options-denied')).toHaveCount(0);
  await expect(details).toHaveCount(0);
  await expect(actors).toHaveCount(0);
  await expect(page.getByRole('status', { name: 'Применённые фильтры' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Убрать Анна/ })).toHaveCount(0);
});

test('@R13 большой список объектов загружается порциями и ищет по всем ключам', async ({
  page,
}) => {
  await session(page, 'admin');
  const objects = Array.from({ length: 10000 }, (_, i) => ({
    type: 'run',
    name: 'Продажи',
    key: String(i),
  }));
  await page.route('**/api/v1/audit/filter-options', (r) =>
    r.fulfill({ json: { ...options, objects } }),
  );
  await page.route('**/api/v1/audit?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/audit');
  const actors = page.getByLabel('Исполнители', { exact: true });
  await actors.click();
  await expect(page.getByRole('option')).toHaveCount(options.actors.length);
  await expect(page.locator('[role="option"]')).toHaveCount(options.actors.length);
  const field = page.getByLabel('Объекты', { exact: true });
  await field.click();
  await expect(page.getByRole('option')).toHaveCount(101);
  await page.getByRole('option', { name: 'Показать ещё' }).click();
  await expect(page.getByRole('option')).toHaveCount(201);
  await field.fill('9999');
  await expect(page.getByRole('option')).toHaveCount(1);
  await field.press('ArrowDown');
  await field.press('Enter');
  await expect(page.getByRole('button', { name: /Убрать .*9999/ })).toBeVisible();
});

test('@G04 168 каталог и аудит сохраняют состояние при обмене режимом', async ({
  page,
  context,
}) => {
  const catalog = await context.newPage();
  await session(catalog, 'admin');
  await session(page, 'admin');
  await catalog.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/audit?*', (r) =>
    r.fulfill({
      json: { items: Array.from({ length: 40 }, (_, id) => ({ ...event, id: id + 1 })), total: 40 },
    }),
  );
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  await catalog.goto('/reports');
  await page.goto('/audit');
  const action = page.getByLabel('Действия', { exact: true });
  await action.fill('применение');
  await action.press('Escape');
  const search = catalog.getByRole('searchbox');
  await search.fill('Продажи');
  await page
    .getByRole('button', { name: /Подробности/ })
    .last()
    .click();
  const position = await page.evaluate(() => scrollY);
  expect(position).toBeGreaterThan(0);
  await accountAction(catalog, 'Светлая');
  const scheme = (value: string) =>
    Promise.all(
      [page, catalog].map((tab) =>
        expect(tab.locator('html')).toHaveAttribute('data-mantine-color-scheme', value),
      ),
    );
  await scheme('light');
  let release!: () => void;
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    '**/api/v1/auth/me',
    async (route) => {
      await delayed;
      await route.fallback();
    },
    { times: 1 },
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Проверяем сессию…')).toBeVisible();
  await expect(page.getByText(/revision.*42/)).toHaveCount(0);
  release();
  await expect(action).toHaveValue('применение');
  await expect(page.getByText(/revision.*42/)).toBeVisible();
  expect(await page.evaluate(() => scrollY)).toBe(position);
  await accountAction(page, 'Системная');
  for (const tab of [page, catalog]) await tab.emulateMedia({ colorScheme: 'dark' });
  await scheme('dark');
  const checked = catalog.waitForResponse('**/api/v1/auth/me');
  await catalog.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(search).toHaveValue('Продажи');
  await expect(page.getByText(/revision.*42/)).toBeVisible();
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await accountLink(page, 'Пароль');
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeVisible();
  await page.goBack();
  await expect(action).toHaveValue('');
  await expect(page.getByText(/revision.*42/)).toHaveCount(0);
});

test('@G04 016 длинный список действий наследует прокрутку кабинета', async ({ page }) => {
  await session(page, 'admin');
  const actions = Array.from({ length: 80 }, (_, i) => 'action.' + i);
  await page.route('**/api/v1/audit/filter-options', (r) =>
    r.fulfill({ json: { ...options, actions } }),
  );
  await page.route('**/api/v1/audit?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/audit');
  const root = page.locator('html');
  const input = page.getByLabel('Действия', { exact: true });
  const list = page.getByRole('listbox', { name: /действия/i });
  for (const [i, color] of [
    'rgb(146, 157, 178) rgb(19, 24, 37)',
    'rgb(85, 95, 112) rgb(233, 236, 242)',
  ].entries()) {
    if (i) await accountAction(page, 'Светлая');
    await input.click();
    await expect(list.getByRole('option')).toHaveCount(actions.length);
    await expect(list).toHaveCSS('scrollbar-color', color);
    await expect(root).toHaveCSS('scrollbar-color', color);
    await list.hover();
    await page.mouse.wheel(0, 200);
    await expect.poll(() => list.evaluate((e) => e.scrollTop)).toBeGreaterThan(0);
    await expect(input).toHaveValue('');
    await input.press('Escape');
  }
  await page.emulateMedia({ forcedColors: 'active' });
  await expect(root).toHaveCSS('scrollbar-color', 'auto');
});

test('@G07 № 089 снятие исполнителя, ошибка применения и обновление принятой выдачи', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  const items = Array.from({ length: 49 }, (_, i) =>
    i ? { ...event, id: i + 1, actor_id: id, actor_login: 'anna', method: 'session' } : event,
  );
  const list = '**/api/v1/audit?*';
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    const rows = params.get('actor_ref') === '["system",""]' ? [event] : items;
    return r.fulfill({ json: { items: rows, total: rows.length } });
  });
  await page.goto('/audit');
  const summary = page.getByRole('status', { name: 'Применённые фильтры' });
  const dirty = page.getByText('Есть неприменённые изменения');
  const apply = page.getByRole('button', { name: 'Применить' });
  const refresh = page.getByRole('button', { name: 'Обновить' });
  await page.getByLabel('Исполнители', { exact: true }).fill('систем');
  await page.getByRole('option', { name: /Система/ }).click();
  await apply.click();
  await expect(page.getByText('Всего: 1', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: /Убрать Система/ }).click();
  await expect(dirty).toBeVisible();
  await page.route(list, (r) => r.fulfill({ status: 503, json: { error: 'unavailable' } }), {
    times: 1,
  });
  await apply.click();
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(summary).toContainText('Система');
  await expect(page.locator('tbody')).toHaveCount(1);
  await page.route(
    '**/api/v1/audit/filter-options',
    (r) => r.fulfill({ status: 503, json: { error: 'unavailable' } }),
    { times: 1 },
  );
  await page.setViewportSize({ width: 360, height: 800 });
  const request = page.waitForRequest(list);
  await refresh.click();
  const retry = page.getByRole('button', { name: 'Повторить загрузку фильтров' });
  await expect(retry).toBeVisible();
  await expect(summary).toContainText('Система');
  await retry.click();
  await expect(retry).toBeHidden();
  await page.getByRole('button', { name: 'Фильтры (1)' }).click();
  expect(new URL((await request).url()).searchParams.get('actor_ref')).toBe('["system",""]');
  await expect(page.getByText('Всего: 1', { exact: true })).toBeVisible();
  await expect(summary).toContainText('Система');
  await expect(dirty).toBeVisible();
  await apply.click();
  await expect(page.getByText('Всего: 49')).toBeVisible();
  await expect(page.locator('tbody')).toHaveCount(49);
  await expect(summary).not.toContainText('Система');
  await expect(dirty).toHaveCount(0);
  await expect(page).toHaveURL('/audit');
});

test('@G07 № 015, 019, 089 период и изменения видны при свёрнутых фильтрах', async ({ page }) => {
  await session(page, 'admin');
  await page.clock.setFixedTime(new Date(time));
  await page.route('**/api/v1/audit?*', (r) => {
    const total = new URL(r.request().url()).searchParams.has('from') ? 27 : 49;
    return r.fulfill({
      json: { items: Array.from({ length: total }, (_, i) => ({ ...event, id: i + 1 })), total },
    });
  });
  await page.goto('/audit');
  const button = (name: string) => page.getByRole('button', { name });
  const apply = button('Применить');
  const period = button('Период, UTC');
  await expect(page.getByText('Всего: 49')).toBeVisible();
  expect((await apply.boundingBox())!.y).toBe((await period.boundingBox())!.y);
  await page.setViewportSize({ width: 360, height: 800 });
  const toggle = button('Фильтры');
  await toggle.click();
  expect((await apply.boundingBox())!.y).toBe((await button('Сбросить').boundingBox())!.y);
  await period.click();
  await page.getByRole('button', { name: '2 января 2026', exact: true }).click();
  await button('31 января 2026').click();
  await page.getByLabel('Время окончания').fill('23:59:58');
  await button('Готово').click();
  await toggle.click();
  await expect(page.getByText('Есть неприменённые изменения')).toBeVisible();
  await toggle.click();
  await apply.click();
  await expect(page.getByText('Всего: 27')).toBeVisible();
  await toggle.click();
  await expect(toggle).toHaveAccessibleName('Фильтры (1)');
  await expect(page.getByRole('status', { name: 'Применённые фильтры' })).toContainText(
    /02\.01\.2026.*31\.01\.2026 23:59:58 UTC/,
  );
  await expect(page.getByText('Есть неприменённые изменения')).toHaveCount(0);
});

test('@A07 № 088 подписи сохраняют тип и ключ при обновлении аудита', async ({ page }) => {
  await session(page, 'admin');
  let name = 'DemoHTTP';
  const saved = { ...event, action: 'connection.test', object_type: 'connection', object_key: id };
  const requests: string[] = [];
  page.on('request', (request) => {
    const { pathname } = new URL(request.url());
    if (pathname.startsWith('/api/v1/') && pathname !== '/api/v1/auth/me') requests.push(pathname);
  });
  await page.route('**/api/v1/audit**', (r) => {
    if (r.request().url().endsWith('/filter-options'))
      return r.fulfill({
        json: {
          ...options,
          objects: [
            { type: 'connection', key: '', name: '' },
            { type: 'connection', key: id, name },
            { type: 'script', key: 'Stock.lua', name: '' },
          ],
        },
      });
    const items = [
      name ? { ...saved, object_name: name } : saved,
      { ...saved, id: 2, object_key: '' },
      {
        ...event,
        id: 3,
        action: 'script.update',
        object_type: 'script',
        object_key: 'Stock.lua',
        result: 'conflict',
        details: {},
      },
    ];
    return r.fulfill({ json: { items, total: items.length } });
  });
  await page.goto('/audit');
  const table = page.getByRole('table');
  await expect(table).toContainText(name);
  await expect(table).not.toContainText(id);
  await expect(table).toContainText('Подключение без сохранения');
  await expect(table).toContainText('Stock.lua');
  await table.getByRole('button').first().click();
  await expect(table.getByText(id, { exact: true })).toBeVisible();
  await table.getByRole('button').last().click();
  await expect(table).toContainText('Нет подробностей');
  await expect(table).not.toContainText(/trace-|request_id/);
  expect(requests).toEqual(['/api/v1/audit']);
  const field = page.getByLabel('Объекты', { exact: true });
  await field.click();
  await expect(
    page.getByRole('option', { name: 'Подключение без сохранения', exact: true }),
  ).toBeVisible();
  await page.getByRole('option', { name: /DemoHTTP/ }).click();
  const refresh = page.getByRole('button', { name: 'Обновить' });
  name = 'Новое имя';
  await refresh.click();
  await expect(table).toContainText(name);
  await expect(page.getByRole('button', { name: /Убрать Новое имя/ })).toBeVisible();
  name = '';
  await refresh.click();
  await expect(page.locator('body')).not.toContainText(/DemoHTTP|Новое имя/);
  await expect(table.getByRole('row').nth(1)).toContainText(id);
});

for (const [theme, color] of Object.entries(colors)) {
  test('@A07 № 014, 017, 018 раскрытие и результаты аудита ' + theme, async ({ page }) => {
    await session(page, 'admin');
    const items = ['success', 'denied', 'conflict', 'failed', 'future'].map((result, index) => ({
      ...event,
      id: index + 1,
      result,
      actor_login: 'long'.repeat(20),
      details: { value: 'x'.repeat(300) },
    }));
    await page.route('**/api/v1/audit?*', (r) =>
      r.fulfill({ json: { items, total: items.length } }),
    );
    await page.goto('/audit');
    if (theme === 'light') await accountAction(page, 'Светлая');
    const table = page.getByRole('table');
    await expectIndicator(table, 'Успех', 'circle-check', color.good);
    await expectIndicator(table, 'Отказ', 'ban', color.warn);
    await expectIndicator(table, 'Конфликт', 'triangle-alert', color.warn);
    await expectIndicator(table, 'Ошибка', 'circle-x', color.bad);
    await expectIndicator(table, 'Неизвестно', 'circle-minus', color.second);
    const button = table.getByRole('button', { name: 'Подробности события 1', exact: true });
    await expect(button).toHaveText('');
    await page.evaluate(() => document.fonts.ready);
    for (const width of [360, 960, 961, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      await button.focus();
      const geometry = () =>
        table.locator('tbody:first-of-type tr:first-child td').evaluateAll((cells) =>
          cells.map((cell) => {
            const { x, width, height } = cell.getBoundingClientRect();
            return { x, width, height };
          }),
        );
      const before = await geometry();
      if (width <= 960) expect((await button.boundingBox())!.width).toBeGreaterThanOrEqual(44);
      else {
        const header = table.getByRole('columnheader', { name: 'Результат' });
        const box = (await header.boundingBox())!;
        expect(box.x).toBe(before[4]!.x);
        expect(box.height).toBeLessThan(40);
      }
      await button.press('Enter');
      await expect(button).toBeFocused();
      await expect(button).toHaveAttribute('aria-expanded', 'true');
      const details = page.locator('#' + (await button.getAttribute('aria-controls')));
      await expect(details).toBeVisible();
      expect((await details.boundingBox())!.width).toBe((await table.boundingBox())!.width);
      expect(await geometry()).toEqual(before);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      await button.press('Escape');
      await expect(button).toBeFocused();
      await expect(button).toHaveAttribute('aria-expanded', 'false');
      expect(await geometry()).toEqual(before);
    }
  });
}

test('@UX01.03 время и фокус в длинном аудите', async ({ page }) => {
  await page.clock.setFixedTime(new Date('2026-12-10T12:00:00Z'));
  await session(page, 'admin');
  const items = Array.from({ length: 50 }, (_, i) => ({ ...event, id: i + 1 }));
  await page.route('**/api/v1/audit?*', (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.goto('/audit');
  await expect(page.getByRole('button', { name: /Подробности/ })).toHaveCount(items.length);
  const period = page.getByRole('button', { name: 'Период, UTC' });
  await period.click();
  await page.getByRole('button', { name: '31 декабря 2026', exact: true }).click();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await page.getByRole('button', { name: 'Готово' }).click();
  await expect(period).toBeFocused();
  await expect(period).toContainText(/31\.12\.2026.*01\.01\.2027 включительно/);
  const apply = page.getByRole('button', { name: 'Применить' });
  const request = page.waitForRequest('**/api/v1/audit?*');
  await apply.click();
  const params = new URL((await request).url()).searchParams;
  expect(params.get('from')).toBe('2026-12-31T00:00:00.000Z');
  expect(params.get('to')).toBe('2027-01-02T00:00:00.000Z');
  await period.click();
  const y = await page.evaluate(() => scrollY);
  for (const label of ['Время начала', 'Время окончания']) {
    const field = page.getByLabel(label);
    await field.fill('12:34:56');
    for (const key of ['End', 'Home', 'PageDown', 'PageUp']) {
      await field.press(key);
      if (key === 'End' || key === 'Home')
        await expect(field).toHaveJSProperty('selectionStart', key === 'End' ? 8 : 0);
      await expect(field).toBeFocused();
      expect(await page.evaluate(() => scrollY)).toBe(y);
    }
  }
  await page.keyboard.press('Escape');
  await expect(period).toBeFocused();
  expect(await page.evaluate(() => scrollY)).toBe(y);
});

test('@UX19.04 вход около полуночи совпадает в профиле, карточке и аудите', async ({ page }) => {
  await session(page, 'admin');
  const at = '2026-01-02T21:04:05Z';
  await page.route('**/api/v1/auth/tokens', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/auth/sessions', (r) =>
    r.fulfill({
      json: {
        items: [
          {
            id,
            created_at: at,
            last_request_at: '2026-01-02T21:05:00Z',
            current: true,
            user_agent: 'Firefox/147.0',
            ip: '192.0.2.1',
          },
        ],
        total: 1,
      },
    }),
  );
  await page.route('**/api/v1/users/' + id, (r) =>
    r.fulfill({
      headers: { ETag: '"v1"' },
      json: {
        id,
        login: 'anna',
        display_name: 'Анна',
        source: 'local',
        role: 'admin',
        permissions: [],
        groups: [],
        disabled: false,
        locked: false,
        telegram_linked: false,
        last_login_at: at,
        created_at: time,
        revision: 1,
      },
    }),
  );
  await page.route('**/api/v1/groups', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/users/*/tokens', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/audit/filter-options', (r) => r.fulfill({ json: options }));
  await page.route('**/api/v1/audit?*', (r) =>
    r.fulfill({
      json: {
        items: [
          {
            ...event,
            created_at: at,
            action: 'auth.login',
            object_type: 'account',
            object_key: 'anna',
            details: {},
            actor_id: id,
            actor_login: 'anna',
            method: 'session',
          },
        ],
        total: 1,
      },
    }),
  );

  for (const url of ['/audit', '/profile', '/users/' + id]) {
    await page.goto(url);
    if (url === '/profile') await page.getByRole('button', { name: 'Firefox' }).press('Enter');
    await expect(page.locator('time[datetime="' + at + '"]:visible')).toHaveText(
      /03\.01\.2026.*00:04:05 GMT\+3/,
    );
    if (url === '/audit') {
      await page.getByRole('button', { name: /Подробности события/ }).press('Enter');
      await expect(page.locator('main')).toContainText(/02\.01\.2026.*21:04:05 UTC/);
    }
  }
});
