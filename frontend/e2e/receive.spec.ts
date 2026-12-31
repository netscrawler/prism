import { readFile } from 'node:fs/promises';
import { ownerRights, readerRights } from './report-rights';
import { expect, test, type Page, type Request, type Route } from '@playwright/test';

const me = {
  id: '00000000-0000-4000-8000-000000000010',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: 'anna@example.org',
  personal_delivery: { email: 'mail-v1', telegram: 'tg-v1' },
  role: 'viewer',
  source: 'local',
  permissions: [],
  groups: ['Север'],
  must_change_password: false,
  telegram_linked: true,
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};
const report = {
  id: '00000000-0000-4000-8000-000000000002',
  revision: 3,
  name: 'sales',
  title: 'Продажи',
  active: true,
  ...readerRights,
  uses_period: false,
  live_enabled: false,
  parameters: [],
  outputs: [
    { node_id: 'north', title: 'Сводка', formats: ['csv'] },
    { node_id: 'south', title: 'Сводка', formats: ['pdf'] },
    { node_id: 'total', title: 'Итоги', formats: ['xlsx'] },
  ],
};
const path = '/reports/' + report.id;
const runs = '**/api/v1' + path + '/runs';
const runId = '00000000-0000-4000-8000-000000000001';
const statusUrl = '/api/v1/runs/' + runId;

async function openReceipt(page: Page) {
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
}

const output = '**/api/v1' + path + '/outputs/north/view';
const generated_at = '2026-12-27T03:00:00Z';
const ready = { status: 'ready', revision: report.revision, generated_at, cached: false };

async function trackRuns(page: Page) {
  const requests: Request[] = [];
  await page.route(runs, (route) => {
    requests.push(route.request());
    return route.fulfill({ status: 202, json: { run_id: runId, status_url: statusUrl } });
  });
  await page.route('**' + statusUrl, (route) =>
    route.fulfill({
      json: {
        id: runId,
        report_id: report.id,
        report_title: report.title,
        created_at: '2026-12-01T10:00:00Z',
        started_at: null,
        finished_at: null,
        period: null,
        mode: requests[0]?.postDataJSON().mode,
        state: 'queued',
        skip_reason: null,
        error: null,
        artifacts: [],
      },
    }),
  );
  return requests;
}

async function receive(page: Page) {
  const requests = await trackRuns(page);
  await page.goto(path);
  await openReceipt(page);
  return requests;
}

test.beforeEach(async ({ page }) => {
  await page.route('**/outputs/*/view', (r) => r.fulfill({ json: { ...ready, no_data: true } }));
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: me }));
  await page.route('**/api/v1' + path, (route) => route.fulfill({ json: report }));
});

for (const mode of ['file', 'telegram']) {
  for (const selection of ['один выход', 'несколько выходов', 'все выходы']) {
    test(`@F16 ${mode} · ${selection}`, async ({ page }) => {
      const requests = await receive(page);
      await expect(page.getByRole('checkbox', { name: /north/ })).toBeChecked();
      await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toHaveAttribute(
        'aria-expanded',
        'true',
      );
      if (mode === 'telegram') await page.getByRole('button', { name: 'Отправить себе' }).click();
      if (selection === 'несколько выходов')
        await page.getByRole('checkbox', { name: /south/ }).check();
      if (selection === 'все выходы')
        await page.getByRole('checkbox', { name: 'Все выходы' }).check();
      expect(requests).toHaveLength(0);
      await page
        .getByRole('button', {
          name: mode === 'file' ? 'Сформировать заново' : 'В мой Telegram',
          exact: true,
        })
        .click();
      await expect(page).toHaveURL('/runs/' + runId);
      await expect(page.getByText('В очереди', { exact: true })).toBeVisible();
      expect(requests).toHaveLength(1);
      const request = requests[0]!;
      expect(request.method()).toBe('POST');
      expect(request.headers()['x-csrf-token']).toBe(me.csrf_token);
      expect(request.postDataJSON()).toEqual({
        mode,
        ...(mode === 'telegram' ? { recipient_version: me.personal_delivery.telegram } : {}),
        report_revision: report.revision,
        params: {},
        ...(selection === 'все выходы'
          ? {}
          : { export_nodes: selection === 'один выход' ? ['north'] : ['north', 'south'] }),
      });
    });
  }
}

test('@F16 без привязки и без выбранного выхода', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...me, telegram_linked: false } }),
  );
  const requests = await receive(page);
  const submit = page.getByRole('button', { name: 'Сформировать заново', exact: true });
  await page.getByRole('checkbox', { name: /north/ }).uncheck();
  await expect(submit).toBeDisabled();
  await page.getByRole('checkbox', { name: /south/ }).check();
  await expect(submit).toBeEnabled();
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await expect(page.getByRole('button', { name: 'В мой Telegram' })).toBeDisabled();
  await expect(page.locator('main a[href="/profile"]')).toBeVisible();
  expect(requests).toHaveLength(0);
});

test('@C08 № 039 @F16 только HTML доступен для скачивания, но не для Telegram', async ({
  page,
}) => {
  await page.route('**/api/v1' + path, (route) =>
    route.fulfill({
      json: { ...report, outputs: [{ node_id: 'sales', title: 'Сводка', formats: ['html'] }] },
    }),
  );
  await page.route('**/dashboards/sales/versions', (route) => route.fulfill({ json: [] }));
  const requests = await receive(page);
  const submit = page.getByRole('button', { name: 'Сформировать заново', exact: true });
  await expect(submit).toBeEnabled();
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await expect(page.getByRole('button', { name: 'В мой Telegram' })).toBeDisabled();
  await expect(page.getByText(/HTML.*не отправ|не отправ.*HTML/i)).toBeVisible();
  await expect(page.getByText(me.email, { exact: true })).toBeVisible();
  expect(requests).toHaveLength(0);
  await page.getByRole('button', { name: 'На мою почту' }).click();
  await expect(page).toHaveURL('/runs/' + runId);
  await expect(page.getByText('Почта', { exact: true })).toBeVisible();
  expect(requests[0]!.postDataJSON()).toEqual({
    mode: 'email',
    recipient_version: 'mail-v1',
    report_revision: 3,
    params: {},
  });
});

test('@F16 двойной клик, потеря ответа и повтор исходного ввода в живом режиме', async ({
  page,
}) => {
  const data = {
    ...report,
    live_enabled: true,
    cache_ttl_minutes: 10,
    parameters: [{ name: 'count', title: 'Количество', type: 'integer', required: true }],
    outputs: [{ node_id: 'sales', title: 'Сводка', formats: ['html', 'pdf'] }],
  };
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      contentType: 'application/json',
      body: JSON.stringify(data).replace('"revision":3', '"revision":9007199254740993'),
    }),
  );
  const requests = await receive(page);
  const first: Request[] = [];
  await page.route(
    runs,
    async (r) => {
      first.push(r.request());
      await r.abort();
    },
    { times: 1 },
  );
  const field = page.getByLabel(/Количество/);
  const submit = page.getByRole('button', { name: 'Сформировать заново', exact: true });
  await expect(submit).toBeDisabled();
  await field.fill('9007199254740995');
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await page.getByRole('button', { name: 'В мой Telegram' }).dblclick();
  const retry = page.getByRole('button', { name: /Проверить исходный запрос/ });
  await expect(retry).toBeVisible();
  expect(requests).toHaveLength(0);
  const rechecked = page.waitForResponse('**/api/v1' + path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await rechecked;
  await expect(retry).toBeVisible();
  await expect(page.getByRole('button', { name: 'Отправить себе' })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
  await field.fill('42');
  await retry.click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(1);
  const request = requests[0]!;
  expect(request.postData()).toBe(first[0]!.postData());
  expect(request.postData()).toContain('"report_revision":9007199254740993');
  expect(request.postData()).toContain('"count":9007199254740995');
  expect(request.headers()['idempotency-key']).toBe(first[0]!.headers()['idempotency-key']);
});

test('@F16 ошибки полей, занятая очередь и смена ревизии без автоповтора', async ({ page }) => {
  const parameters = ['city', 'branch'].map((name) => ({ name, type: 'string', default: 'Север' }));
  await page.route('**/api/v1' + path, (r) => r.fulfill({ json: { ...report, parameters } }));
  const keys: string[] = [];
  await page.route(runs, (r) => {
    keys.push(r.request().headers()['idempotency-key']!);
    if (keys.length === 1)
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: parameters.map(({ name }) => ({
            code: 'invalid',
            path: '/params/' + name,
            message: 'Ошибка ' + name,
          })),
        },
      });
    if (keys.length === 2)
      return r.fulfill({
        status: 429,
        headers: { 'Retry-After': '2' },
        json: { error: 'queue_full' },
      });
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto(path);
  await openReceipt(page);
  const submit = page.getByRole('button', { name: 'Сформировать заново', exact: true });
  await submit.click();
  for (const { name } of parameters) {
    const field = page.getByLabel(name);
    await expect(field).toHaveAccessibleDescription(/Проверьте значение/);
    await expect(page.getByText('Ошибка ' + name)).toHaveCount(0);
    await field.fill('Юг');
    await expect(field).not.toHaveAccessibleDescription(/Проверьте значение/);
  }
  await expect(submit).toBeDisabled();
  await page.getByRole('button', { name: 'Применить изменения' }).click();
  await submit.click();
  await expect(page.getByText(/Очередь заполнена/)).toBeVisible();
  await expect(submit).toBeDisabled();
  await expect(submit).toBeEnabled();
  await submit.click();
  await page.getByRole('button', { name: 'Обновить отчёт' }).click();
  await expect(page.getByLabel('city')).toBeVisible();
  expect(keys).toHaveLength(3);
  expect(new Set(keys).size).toBe(3);
});

test('@F16 сервер обнаружил отвязку, после проверки профиля перечитываем отчёт', async ({
  page,
}) => {
  let reads = 0,
    posts = 0;
  await page.route('**/api/v1/auth/{sessions,tokens}', (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  await page.route('**/api/v1' + path, (r) => {
    reads++;
    return r.fulfill({ json: report });
  });
  await page.route(runs, (r) => {
    posts++;
    return r.fulfill({ status: 409, json: { error: 'telegram_not_linked', request_id: 'tg-409' } });
  });
  await page.goto(path);
  await openReceipt(page);
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await page.getByRole('button', { name: 'В мой Telegram', exact: true }).click();
  await expect(page.locator('main a[href="/profile"]')).toBeVisible();
  await expect(page.getByText('tg-409')).toHaveCount(0);
  await page.locator('main a[href="/profile"]').click();
  await page.getByRole('button', { name: 'Проверить привязку' }).click();
  await expect(page.getByText('Привязка найдена.')).toBeVisible();
  await page.getByText(/к отчёту/i).click();
  await expect(page).toHaveURL(path);
  await openReceipt(page);
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toBeVisible();
  expect(reads).toBeGreaterThan(1);
  expect(posts).toBe(1);
});

for (const archived of [false, true]) {
  test('@F16 получение скрыто · ' + (archived ? 'архив' : 'выключен'), async ({ page }) => {
    await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
    const nodes = report.outputs.map(({ node_id, title, formats }) => ({
      id: node_id,
      component: 'snk.report',
      properties: { title, formats },
    }));
    await page.route('**/api/v1' + path, (r) =>
      r.fulfill({
        json: {
          id: report.id,
          revision: 1,
          archived,
          active: archived,
          ...ownerRights,
          dsl: { name: report.name, title: report.title, active: archived, nodes },
        },
      }),
    );
    await page.route(output, (r) => r.fulfill({ json: { status: 'unavailable' } }));
    await page.goto(path);
    await expect(page.getByText('Готовый результат недоступен.', { exact: false })).toBeVisible();
    await expect(page.getByText(/Запуск недоступен/)).toHaveCount(0);
    await expect(page.getByRole('link', { name: /north/ })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toHaveCount(0);
  });
}

test('@F16 поздний ответ не открывает запуск после ухода', async ({ page }) => {
  const requests = await receive(page);
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(runs, async (r) => {
    await wait;
    await r.fallback();
  });
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const pending = page.waitForRequest(runs);
  await page.getByRole('button', { name: 'Сформировать заново', exact: true }).click();
  await pending;
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await expect(page).toHaveURL('/reports');
  release();
  await expect.poll(() => requests.length).toBe(1);
  await expect(page.getByRole('searchbox')).toBeVisible();
  await expect(page).toHaveURL('/reports');
});

test('@F16 ошибки получения не скрывают последующую ошибку живого отчёта', async ({ page }) => {
  const data = {
    ...report,
    live_enabled: true,
    cache_ttl_minutes: 10,
    parameters: [{ name: 'city', title: 'Город', type: 'string', required: true }],
    outputs: [{ node_id: 'sales', title: 'Сводка', formats: ['html'] }],
  };
  await page.route('**/api/v1' + path, (r) => r.fulfill({ json: data }));
  for (const [url, code] of [
    [runs, 'param_pattern'],
    ['**/dashboards/sales/live', 'param_enum'],
  ] as const) {
    await page.route(url, (r) =>
      r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: '/params/city', code }],
        },
      }),
    );
  }
  await page.goto(path);
  const city = page.getByLabel('Город');
  await city.fill('Москва');
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await page.getByRole('button', { name: 'Сформировать заново', exact: true }).click();
  await expect(city).toHaveAccessibleDescription(/Значение не соответствует шаблону/);
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await city.fill('Казань');
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(city).toHaveAccessibleDescription(/Выберите значение из списка/);
});

test('@F16 отчёт выключен во время выбора выходов', async ({ page }) => {
  await page.route(runs, (r) => r.fulfill({ status: 409, json: { error: 'report_inactive' } }));
  await page.goto(path);
  await openReceipt(page);
  await page.getByRole('button', { name: 'Сформировать заново', exact: true }).click();
  await expect(page.getByText(/Отчёт выключен/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Обновить отчёт' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toHaveCount(0);
});

test('@F16 повтор Telegram после отвязки доступен только в личной отправке', async ({ page }) => {
  const requests = await receive(page);
  await page.route(runs, (r) => r.abort(), { times: 1 });
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await page.getByRole('button', { name: 'В мой Telegram', exact: true }).click();
  const retry = page.getByRole('button', { name: 'Проверить исходный запрос' });
  await expect(retry).toBeEnabled();
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, telegram_linked: false } }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByRole('link', { name: /Привязать Telegram/ })).toBeVisible();
  await expect(retry).toBeEnabled();
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await expect(retry).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Новый запуск' })).toBeEnabled();
  expect(requests).toHaveLength(0);
});

test('@C05 однократное представление без HTML ждёт свой результат после фокуса и не отправляет отчёт', async ({
  page,
}) => {
  const starts: Request[] = [];
  const sends: Request[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/runs') || r.url().endsWith('/live')) sends.push(r);
  });
  await page.route(output, (r) => {
    starts.push(r.request());
    return r.fulfill({ status: 202, json: { status: 'refreshing', wait_id: 'view-key' } });
  });
  const result_url = '/api/v1' + path + '/outputs/north/view/' + runId;
  await page.route('**' + result_url, (r) =>
    r.fulfill({ contentType: 'text/html; charset=utf-8', body: '<p>Продажи за месяц</p>' }),
  );
  let polls = 0;
  await page.route('**/view-status', (r) => {
    expect(r.request().headers()['x-view-wait']).toBe('view-key');
    return ++polls === 1
      ? r.fulfill({ status: 202, json: { status: 'refreshing', wait_id: 'view-key' } })
      : r.fulfill({ json: { ...ready, result_url } });
  });
  await page.goto(path);
  await expect(page.getByText('Обновляем данные…')).toBeVisible();
  await expect.poll(() => polls).toBeGreaterThan(0);
  const check = page.waitForResponse('**/api/v1' + path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await check;
  await expect(page.locator('iframe')).toBeVisible();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Продажи за месяц');
  await expect(page.locator('iframe')).toHaveAttribute('sandbox', 'allow-scripts');
  await expect(page.locator('time')).toHaveAttribute('datetime', generated_at);
  await expect(page.getByLabel('Автообновление')).toHaveCount(0);
  expect(starts).toHaveLength(1);
  expect(starts[0]!.postDataJSON()).toEqual({ params: {}, report_revision: report.revision });
  expect(sends).toHaveLength(0);
});

test('@C05 неполные параметры ждут применения, после потери ответа нет автоповтора', async ({
  page,
}) => {
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: {
        ...report,
        parameters: [{ name: 'city', title: 'Город', type: 'string', required: true }],
      },
    }),
  );
  let starts = 0;
  await page.route(output, (r) => {
    starts++;
    return r.abort();
  });
  await page.goto(path);
  const apply = page.getByRole('button', { name: 'Применить' });
  await expect(apply).toBeDisabled();
  await page.getByLabel('Город').fill('Омск');
  await expect(apply).toBeEnabled();
  expect(starts).toBe(0);
  await apply.click();
  await expect(page.getByRole('alert')).toBeVisible();
  const check = page.waitForResponse('**/api/v1' + path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await check;
  await expect(page.getByRole('alert')).toBeVisible();
  expect(starts).toBe(1);
});

test('@C07 № 038 скачивание и отправка раскрываются без запуска и потери ввода', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: { ...report, parameters: [{ name: 'city', title: 'Город', type: 'string' }] },
    }),
  );
  const posts: Request[] = [];
  await page.route(runs, (r) => {
    posts.push(r.request());
    return r.abort();
  });
  await page.goto(path);
  const city = page.getByLabel('Город');
  await city.fill('Омск');
  const download = page.getByRole('button', { name: 'Скачать', exact: true });
  const send = page.getByRole('button', { name: 'Отправить себе' });
  await expect(download).toBeVisible();
  await expect(send).toBeVisible();
  await expect(page.getByText('Получение для себя')).toHaveCount(0);
  await download.press('Enter');
  await expect(page.getByText(/по текущему описанию/)).toBeVisible();
  const south = page.getByRole('checkbox', { name: /south/ });
  await south.check();
  await expect(page.getByText('Форматы · CSV, PDF')).toBeVisible();
  await south.press('Escape');
  await expect(download).toBeFocused();
  await expect(south).toBeHidden();
  await send.press('Enter');
  await expect(south).toBeChecked();
  const telegram = page.getByRole('button', { name: 'В мой Telegram' });
  await expect(telegram).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сформировать заново' })).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await telegram.press('Escape');
  await expect(send).toBeFocused();
  await expect(city).toHaveValue('Омск');
  expect(posts).toHaveLength(0);
});

test('@C07 № 038 ошибка Telegram остаётся видимой после закрытия', async ({ page }) => {
  await page.route(runs, (r) => r.fulfill({ status: 422, json: { error: 'nothing_to_deliver' } }));
  await page.goto(path);
  const send = page.getByRole('button', { name: 'Отправить себе' });
  await send.click();
  await page.getByRole('button', { name: 'В мой Telegram' }).click();
  const error = page.getByRole('alert').filter({ hasText: 'Нет форматов для Telegram' });
  await expect(error).toBeVisible();
  await send.press('Escape');
  await expect(error).toBeVisible();
});

test('@C08 № 039 повтор после смены адреса сохраняет исходную команду', async ({ page }) => {
  const requests = await receive(page);
  await page.route(
    runs,
    (r) => {
      requests.push(r.request());
      return r.abort();
    },
    { times: 1 },
  );
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await page.getByRole('button', { name: 'На мою почту' }).click();
  const retry = page.getByRole('button', { name: /Проверить исходный запрос · почта/ });
  await expect(retry).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        ...me,
        email: 'new@example.org',
        personal_delivery: { email: 'mail-v2', telegram: null },
      },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('new@example.org')).toBeVisible();
  await expect(page.getByRole('button', { name: 'В мой Telegram' })).toBeDisabled();
  await page.getByRole('checkbox', { name: 'Все выходы' }).check();
  await retry.click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(2);
  expect(requests[0]!.postDataJSON().recipient_version).toBe('mail-v1');
  expect(requests[1]!.postData()).toBe(requests[0]!.postData());
  expect(requests[1]!.headers()['idempotency-key']).toBe(requests[0]!.headers()['idempotency-key']);
});

test('@C08 № 039 после смены назначения нужно подтвердить новый адрес', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 720 });
  const address = 'a'.repeat(60) + '@example.org';
  const requests = await receive(page);
  await page.route(runs, (r) => r.fulfill({ status: 409, json: { error: 'recipient_changed' } }), {
    times: 1,
  });
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  const email = page.getByRole('button', { name: 'На мою почту' });
  await email.click();
  await expect(page.getByRole('alert')).toContainText('Получатель изменился');
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        ...me,
        email: address,
        personal_delivery: { email: 'mail-v2', telegram: null },
      },
    }),
  );
  await page.getByRole('button', { name: 'Обновить профиль' }).click();
  const recipient = page.getByText(address);
  await expect(recipient).toBeVisible();
  expect(
    await recipient.evaluate(
      (node) =>
        node.scrollWidth <= node.clientWidth &&
        node.getBoundingClientRect().right <= window.innerWidth,
    ),
  ).toBe(true);
  expect(requests).toHaveLength(0);
  await email.click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests[0]!.postDataJSON().recipient_version).toBe('mail-v2');
});

for (const email of ['', me.email]) {
  test('@C08 № 039 недоступна почта · ' + (email ? 'нет SMTP' : 'нет адреса'), async ({ page }) => {
    await page.route('**/api/v1/auth/me', (r) =>
      r.fulfill({
        json: { ...me, email, personal_delivery: { ...me.personal_delivery, email: null } },
      }),
    );
    const requests = await receive(page);
    await page.getByRole('button', { name: 'Отправить себе' }).click();
    await expect(page.getByRole('button', { name: 'На мою почту' })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'В мой Telegram' })).toBeEnabled();
    expect(requests).toHaveLength(0);
  });
}

for (const [action, city, preset] of [
  ['Вернуть применённые условия', 'Москва', 'today'],
  ['Применить изменения', 'Рязань', 'yesterday'],
] as const) {
  test(`@UX01.02 ${action} перед получением CSV и текста`, async ({ page }) => {
    await page.route('**/api/v1' + path, (r) =>
      r.fulfill({
        json: {
          ...report,
          uses_period: true,
          period_presets: ['today', 'yesterday'],
          parameters: [{ name: 'city', title: 'Город', type: 'string', default: 'Москва' }],
          outputs: [{ ...report.outputs[0], formats: ['csv', 'text'] }, report.outputs[1]],
        },
      }),
    );
    const result_url = '/api/v1' + path + '/outputs/north/view/' + runId;
    const views: string[] = [];
    await page.route(output, (r) => {
      views.push(r.request().postDataJSON().params.city);
      return r.fulfill({ json: { ...ready, result_url } });
    });
    await page.route('**' + result_url, (r) =>
      r.fulfill({ contentType: 'text/html; charset=utf-8', body: views.at(-1) }),
    );
    const requests = await receive(page);
    await openReceipt(page);
    const body = page.frameLocator('iframe').locator('body');
    await expect(body).toHaveText('Москва');
    const field = page.getByLabel('Город');
    const period = page.getByLabel('Период', { exact: true });
    await field.fill('Рязань');
    await period.selectOption('yesterday');
    await expect(
      page.getByRole('status').filter({ hasText: 'Изменения не применены' }),
    ).toContainText('Сегодня');
    await page.getByRole('button', { name: 'Отправить себе' }).click();
    await expect(page.getByRole('button', { name: 'На мою почту' })).toBeDisabled();
    await openReceipt(page);
    const submit = page.getByRole('button', { name: 'Сформировать заново' });
    await expect(submit).toBeDisabled();
    await expect(page.getByText(/Москва/)).toBeVisible();
    await page.getByRole('button', { name: action, exact: true }).click();
    await expect(field).toHaveValue(city);
    await expect(period).toHaveValue(preset);
    await expect(body).toHaveText(city);
    await expect(page.getByText(new RegExp(city))).toBeVisible();
    expect(views).toEqual(city === 'Москва' ? ['Москва'] : ['Москва', 'Рязань']);
    expect(requests).toHaveLength(0);

    await checkFiles(page, requests, city, preset);
  });
}

async function checkFiles(
  page: Page,
  requests: Request[],
  city: string,
  expected: string | { from: string; to: string },
) {
  const day = typeof expected === 'string' ? expected : expected.from;
  const files = ['csv', 'text'].map((format, i) => {
    const id = '00000000-0000-4000-8000-00000000000' + (i + 3);
    return {
      id,
      format,
      name: format === 'csv' ? 'north.csv' : 'north.txt',
      content_type: format === 'csv' ? 'text/csv' : 'text/plain',
      export_node: 'north',
      expires_at: new Date(Date.now() + 3600000).toISOString(),
      download_url: statusUrl + '/artifacts/' + id,
    };
  });
  function content(format: string) {
    const { params, period } = requests[0]!.postDataJSON();
    const start = period.preset ?? period.from;
    return format === 'csv' ? `${params.city},${start}` : `${params.city} · ${start}`;
  }
  await page.route('**' + statusUrl, (r) =>
    r.fulfill({
      json: {
        id: runId,
        report_id: report.id,
        report_title: report.title,
        created_at: generated_at,
        mode: 'file',
        state: 'succeeded',
        artifacts: files.map((f) => ({ ...f, size_bytes: Buffer.byteLength(content(f.format)) })),
      },
    }),
  );
  for (const f of files)
    await page.route('**' + f.download_url, (r) =>
      r.fulfill({ contentType: f.content_type, body: content(f.format) }),
    );
  await page.getByRole('button', { name: 'Сформировать заново' }).click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(1);
  expect(requests[0]!.postDataJSON()).toEqual({
    mode: 'file',
    report_revision: report.revision,
    export_nodes: ['north'],
    params: { city },
    period: typeof expected === 'string' ? { preset: expected } : expected,
  });
  for (const f of files) {
    const download = page.waitForEvent('download');
    await page.getByRole('button', { name: new RegExp('Скачать.*' + f.name) }).click();
    expect(await readFile(await (await download).path(), 'utf8')).toBe(
      f.format === 'csv' ? `${city},${day}` : `${city} · ${day}`,
    );
  }
}

for (const viaOther of [false, true]) {
  test(
    '@UX01.04 Казань за вчера до файлов ' + (viaOther ? 'через второй HTML' : 'напрямую'),
    async ({ page }) => {
      const dashboards = path + '/dashboards/';
      await page.route('**/api/v1' + path, (r) =>
        r.fulfill({
          json: {
            ...report,
            live_enabled: true,
            cache_ttl_minutes: 10,
            uses_period: true,
            period_presets: ['today', 'yesterday'],
            parameters: [{ name: 'city', title: 'Город', type: 'string', default: 'Все' }],
            outputs: [
              ...['sales', 'other'].map((node_id) => ({
                node_id,
                title: 'Продажи',
                formats: ['html'],
                dashboard: true,
              })),
              { ...report.outputs[0], formats: ['csv', 'text'] },
            ],
          },
        }),
      );
      await page.route('**/dashboards/*/live', (r) =>
        r.fulfill({
          json: { ...ready, result_url: new URL(r.request().url()).pathname + '/' + runId },
        }),
      );
      await page.route('**/dashboards/*/live/' + runId, (r) =>
        r.fulfill({
          contentType: 'text/html; charset=utf-8',
          body: `<button onclick='parent.postMessage({type:"on_click",block_id:"cities",row_index:0},"*")'>Казань</button>`,
        }),
      );
      await page.route('**/dashboards/sales/click', (r) =>
        r.fulfill({ json: { action: 'filter', params: { city: 'Казань' } } }),
      );
      const requests = await receive(page);
      await page.keyboard.press('Escape');
      const period = page.getByLabel('Период', { exact: true });
      const city = page.getByLabel('Город');
      await period.selectOption('yesterday');
      await page.getByRole('button', { name: 'Применить', exact: true }).click();
      await page.frameLocator('iframe').getByRole('button', { name: 'Казань' }).click();
      await expect(city).toHaveValue('Казань');
      if (viaOther) await page.getByRole('link', { name: /other/ }).click();
      await expect(city).toHaveValue('Казань');
      await city.fill('Черновик');
      const view = page.waitForRequest(output);
      const file = page.getByRole('link', { name: /north/ });
      await file.click();
      expect((await view).postDataJSON()).toMatchObject({
        params: { city: 'Казань' },
        period: { preset: 'yesterday' },
      });
      await expect(city).toHaveValue('Казань');
      await expect(period).toHaveValue('yesterday');
      await page.goBack();
      await expect(page).toHaveURL(dashboards + (viaOther ? 'other' : 'sales'));
      await expect(page.locator('iframe')).toBeVisible();
      await file.click();
      await expect(file).toHaveAttribute('aria-current', 'page');
      await expect(city).toHaveValue('Казань');
      await openReceipt(page);
      await checkFiles(page, requests, 'Казань', 'yesterday');
    },
  );
}

async function openSaved(page: Page, preset = 'today', city: string | null = 'Самара') {
  const requests = await trackRuns(page);
  const versions = path + '/dashboards/north/versions';
  const saved = '00000000-0000-4000-8000-000000000009';
  const period =
    preset === 'today'
      ? { from: '2026-12-27T00:00:00+03:00', to: '2026-12-28T00:00:00+03:00' }
      : { from: '2026-12-26T00:00:00+03:00', to: '2026-12-27T00:00:00+03:00' };
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: {
        ...report,
        uses_period: true,
        period_presets: ['today', 'yesterday'],
        parameters: [
          { name: 'city', title: 'Город', type: 'string', default: 'Все', enum: ['Все', 'Самара'] },
        ],
        outputs: [{ ...report.outputs[0], formats: ['html', 'csv', 'text'] }, report.outputs[1]],
      },
    }),
  );
  await page.route('**/api/v1' + versions, (r) =>
    r.fulfill({
      json: [
        {
          run_id: saved,
          report_revision: 1,
          created_at: generated_at,
          params: city ? { city } : {},
          period: { ...period, preset, timezone: me.report_timezone },
        },
      ],
    }),
  );
  await page.route('**/api/v1' + versions + '/' + saved, (r) =>
    r.fulfill({ contentType: 'text/html; charset=utf-8', body: '<p>Продажи</p>' }),
  );
  await page.goto(versions + '/' + saved);
  await expect(page.locator('iframe')).toBeVisible();
  return { requests, period };
}

async function openRecalculation(page: Page) {
  await openReceipt(page);
  await expect(page.getByRole('button', { name: 'Сформировать заново' })).toBeHidden();
  await page.getByRole('button', { name: /^Пересчитать по текущему/ }).click();
}

for (const preset of ['today', 'yesterday']) {
  test(`@UX01.06 Самара и точный период снимка в CSV · ${preset}`, async ({ page }) => {
    const { requests, period } = await openSaved(page, preset);
    await openRecalculation(page);
    await expect(page.getByLabel('Город')).toHaveValue('=Самара');
    await expect(page.getByLabel('Период', { exact: true })).toHaveValue('custom');
    expect(requests).toHaveLength(0);
    await checkFiles(page, requests, 'Самара', period);
  });
}

test('@UX02.05 Escape работает во время пересчёта и после поздней ошибки', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await openSaved(page);
  await openRecalculation(page);
  let hold!: (route: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  await page.route(runs, hold);
  await page.getByRole('button', { name: 'Сформировать заново' }).press('Enter');
  const route = await pending;
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: /^Пересчитать по текущему/ })).toBeFocused();
  await page.keyboard.press('Escape');
  await route.fulfill({ status: 500, json: { error: 'internal_error' } });
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toBeFocused();
});

test('@UX01.06 отправка себе по условиям снимка', async ({ page }) => {
  const { requests, period } = await openSaved(page, 'yesterday');
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await expect(page.getByLabel('Город')).toHaveValue('=Самара');
  expect(requests).toHaveLength(0);
  await page.getByRole('button', { name: 'На мою почту' }).click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(1);
  expect(requests[0]!.postDataJSON()).toMatchObject({
    mode: 'email',
    report_revision: report.revision,
    export_nodes: ['north'],
    params: { city: 'Самара' },
    period,
  });
});

test('@UX01.06 вся сеть только после выбора текущих значений', async ({ page }) => {
  const { requests } = await openSaved(page, 'yesterday');
  await openRecalculation(page);
  const defaults = page.getByRole('button', { name: 'Текущие значения по умолчанию' });
  await defaults.click();
  await expect(page.getByLabel('Город')).toHaveValue('=Все');
  await page.getByRole('button', { name: 'Условия снимка' }).click();
  await expect(page.getByLabel('Город')).toHaveValue('=Самара');
  await defaults.click();
  expect(requests).toHaveLength(0);
  await checkFiles(page, requests, 'Все', 'today');
});

for (const city of [null, 'Уфа']) {
  test(`@UX01.06 город снимка ${city ? 'исключён из списка' : 'неизвестен'}`, async ({ page }) => {
    const { requests, period } = await openSaved(page, 'today', city);
    await openRecalculation(page);
    await expect(page.getByRole('button', { name: 'Сформировать заново' })).toBeDisabled();
    await page.getByLabel('Город').selectOption({ label: 'Самара' });
    expect(requests).toHaveLength(0);
    await checkFiles(page, requests, 'Самара', period);
  });
}

test('@UX01.06 удалённый параметр блокирует повтор до явной смены условий', async ({ page }) => {
  const { requests } = await openSaved(page);
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: {
        ...report,
        uses_period: true,
        period_presets: ['today'],
        outputs: [{ ...report.outputs[0], formats: ['html', 'csv'] }, report.outputs[1]],
      },
    }),
  );
  await page.reload();
  await openRecalculation(page);
  await expect(page.getByRole('alert')).toContainText('city');
  const submit = page.getByRole('button', { name: 'Сформировать заново' });
  await expect(submit).toBeDisabled();
  await page.getByRole('button', { name: 'Текущие значения по умолчанию' }).click();
  await expect(submit).toBeEnabled();
  await page.getByRole('button', { name: 'Условия снимка' }).click();
  await expect(submit).toBeDisabled();
  expect(requests).toHaveLength(0);
});

const unlinked = {
  ...me,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  email: '',
};

test('@UX01.07 привязка помогает только при выборе подходящего формата', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: unlinked }));
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: {
        ...report,
        outputs: [{ ...report.outputs[0], formats: ['html'] }, report.outputs[1]],
      },
    }),
  );
  const requests = await trackRuns(page);
  await page.goto(path);
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  const link = page.getByRole('link', { name: /Привязать Telegram/ });
  await expect(page.getByText(/HTML не отправляется/)).toBeVisible();
  await expect(link).toHaveCount(0);
  await expect(page.getByText(/администратору/)).toBeVisible();
  await page.getByRole('checkbox', { name: /south/ }).check();
  await expect(link).toBeVisible();
  await page.getByRole('checkbox', { name: 'Все выходы' }).uncheck();
  await expect(link).toHaveCount(0);
  await page.getByRole('checkbox', { name: /north/ }).check();
  await openReceipt(page);
  await expect(page.getByRole('button', { name: 'Сформировать заново' })).toBeEnabled();
  expect(requests).toHaveLength(0);
});

for (const outcome of ['отмена', 'привязка', 'новая редакция', 'отзыв права', 'смена сессии']) {
  test('@UX01.07 возврат из профиля · ' + outcome, async ({ page }) => {
    if (outcome === 'привязка') await page.clock.install();
    let profile: typeof me | typeof unlinked = unlinked;
    let reads = 0;
    const source = {
      ...report,
      uses_period: true,
      period_presets: ['today', 'yesterday'],
      parameters: [{ name: 'city', title: 'Город', type: 'string', default: 'Москва' }],
    };
    await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: profile }));
    await page.route('**/api/v1/auth/sessions', (r) =>
      r.fulfill({ json: { items: [], total: 0 } }),
    );
    await page.route('**/api/v1' + path, (r) => {
      reads++;
      return r.fulfill({ json: source });
    });
    const requests = await trackRuns(page);
    await page.goto(path);
    await page.getByRole('link', { name: /south/ }).click();
    const city = page.getByLabel('Город');
    const period = page.getByLabel('Период', { exact: true });
    await city.fill('Рязань');
    await period.selectOption('yesterday');
    await page.getByRole('button', { name: 'Применить', exact: true }).click();
    const send = page.getByRole('button', { name: 'Отправить себе' });
    await send.click();
    await expect(page.getByText('Город = Рязань').first()).toBeVisible();
    await page.getByRole('checkbox', { name: /total/ }).check();
    await page.getByRole('link', { name: /Привязать Telegram/ }).click();
    await expect(page).toHaveURL('/profile');
    expect(await page.evaluate(() => JSON.stringify(history.state))).not.toContain('Рязань');
    await expect(page.getByRole('link', { name: 'Вернуться к отчёту' })).toBeVisible();
    if (outcome === 'привязка' || outcome === 'смена сессии') {
      if (outcome === 'привязка') await page.clock.fastForward(360000);
      profile = outcome === 'привязка' ? me : { ...unlinked, csrf_token: 'another' };
      await page.getByRole('button', { name: 'Проверить привязку' }).click();
      if (outcome === 'привязка') await expect(page.getByText('Привязка найдена.')).toBeVisible();
      else await expect(page.getByRole('button', { name: 'Проверить привязку' })).toBeEnabled();
    }
    if (outcome === 'новая редакция') {
      source.revision++;
      await page.route('**/outputs/south/view', (r) =>
        r.fulfill({ json: { ...ready, revision: source.revision, no_data: true } }),
      );
    }
    if (outcome === 'отзыв права') source.actions = { ...source.actions, use: false };
    const before = reads;
    await page.getByRole('link', { name: 'Вернуться к отчёту' }).click();
    await expect(page).toHaveURL(path);
    await expect(page.getByRole('link', { name: /south/ })).toHaveAttribute('aria-current', 'page');
    expect(reads).toBeGreaterThan(before);
    if (outcome === 'привязка' || outcome === 'отмена') {
      await expect(city).toHaveValue('Рязань');
      await expect(period).toHaveValue('yesterday');
      await send.click();
      await expect(page.getByRole('checkbox', { name: /total/ })).toBeChecked();
      await expect(page.getByRole('button', { name: 'В мой Telegram' })).toBeEnabled({
        enabled: outcome === 'привязка',
      });
    } else {
      await expect(page.getByText(/Выберите условия заново/)).toBeVisible();
      await expect(page.locator('input[value="Рязань"]')).toHaveCount(0);
      if (outcome === 'отзыв права') await expect(send).toHaveCount(0);
    }
    expect(requests).toHaveLength(0);
  });
}

test('@UX01.07 отказ Telegram сохраняется при возврате без проверки', async ({ page }) => {
  await page.route('**/api/v1/auth/sessions', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  let posts = 0;
  await page.route(runs, (r) => {
    posts++;
    return r.fulfill({ status: 409, json: { error: 'telegram_not_linked' } });
  });
  await page.goto(path);
  const send = page.getByRole('button', { name: 'Отправить себе' });
  await send.click();
  const telegram = page.getByRole('button', { name: 'В мой Telegram' });
  await telegram.click();
  const link = page.getByRole('link', { name: /Привязать Telegram/ });
  await expect(link).toBeVisible();
  const north = page.getByRole('checkbox', { name: /north/ });
  await north.uncheck();
  await expect(page.getByRole('alert')).not.toContainText('профиле');
  await north.check();
  await link.click();
  await expect(page.getByRole('button', { name: 'Привязать Telegram' })).toBeVisible();
  await page.getByRole('link', { name: 'Вернуться к отчёту' }).click();
  await send.click();
  await expect(telegram).toBeDisabled();
  expect(posts).toBe(1);
});

test('@UX19.01 @UX03.04 повторный вход после отказа отправки не повторяет POST', async ({
  page,
}) => {
  let active = true;
  let sends = 0;
  let verified = false;
  await page.route('**/api/v1/auth/me', (route) => {
    if (!active) return route.fulfill({ status: 401 });
    if (sends) verified = true;
    return route.fulfill({ json: me });
  });
  await page.route(runs, (route) => {
    sends++;
    active = false;
    return route.fulfill({ status: 401, json: { error: 'unauthorized' } });
  });
  await page.route('**/api/v1/auth/login', (route) => {
    active = true;
    return route.fulfill({ json: me });
  });
  await page.goto(path);
  const send = page.getByRole('button', { name: 'Отправить себе' });
  await send.click();
  await page.getByRole('button', { name: 'В мой Telegram', exact: true }).click();
  await expect(page.getByText(/Сеанс завершён.*Войдите снова/)).toBeVisible();
  await expect(page.getByText(report.title)).toHaveCount(0);
  await page.getByLabel('Логин', { exact: true }).fill(me.login);
  await page.getByLabel('Пароль', { exact: true }).fill('test');
  await page.getByRole('button', { name: 'Войти' }).click();
  await expect(send).toBeVisible();
  await expect(page).toHaveURL(path);
  expect(verified).toBe(true);
  expect(sends).toBe(1);
});

for (const choice of ['проверка', 'новый запуск', 'истечение срока']) {
  test('@UX19.01 потерян ответ после приёма файла · ' + choice, async ({ page }) => {
    await page.clock.install();
    const requests = await receive(page);
    const jobs = new Set<string>();
    await page.route(runs, (route) => {
      const request = route.request();
      requests.push(request);
      jobs.add(request.headers()['idempotency-key']!);
      if (requests.length === 1) return route.abort();
      return route.fulfill({ status: 202, json: { run_id: runId, status_url: statusUrl } });
    });
    const start = page.getByRole('button', { name: 'Сформировать заново' });
    await start.press('Enter');
    const check = page.getByRole('button', { name: 'Проверить исходный запрос · файл' });
    await expect(check).toBeFocused();
    await expect(start).toBeHidden();
    const journal = page.getByRole('link', { name: 'Открыть журнал отчёта' });
    await expect(journal).toHaveAttribute('href', '/runs');
    if (choice === 'истечение срока') {
      await page.clock.fastForward(86400000);
      await expect(check).toBeHidden();
      await page.route('**/api/v1/runs?*', (route) =>
        route.fulfill({ json: { items: [], total: 0 } }),
      );
      const list = page.waitForRequest(/\/api\/v1\/runs\?/);
      await journal.press('Enter');
      expect(new URL((await list).url()).searchParams.get('report_id')).toBe(report.id);
      await expect(page).toHaveURL('/runs');
      expect(requests).toHaveLength(1);
      return;
    }
    await page.getByRole('checkbox', { name: /south/ }).check();
    if (choice === 'новый запуск') {
      await page.getByRole('button', { name: 'Новый запуск' }).click();
      expect(requests).toHaveLength(1);
      await start.click();
    } else await check.press('Enter');
    await expect(page).toHaveURL('/runs/' + runId);
    expect(requests).toHaveLength(2);
    expect(jobs.size).toBe(choice === 'проверка' ? 1 : 2);
    expect(requests[1]!.postDataJSON().export_nodes).toEqual(
      choice === 'проверка' ? ['north'] : ['north', 'south'],
    );
  });
}

test('@UX19.01 другой выход не скрывает неизвестный результат при возврате', async ({ page }) => {
  const requests = await receive(page);
  await openReceipt(page);
  await page.getByRole('link', { name: /south/ }).click();
  await openReceipt(page);
  await page.route(runs, (route) => {
    requests.push(route.request());
    return route.abort();
  });
  await page.getByRole('button', { name: 'Сформировать заново' }).click();
  await expect(page.getByRole('button', { name: /Проверить исходный/ })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('link', { name: 'Открыть журнал отчёта' })).toBeVisible();
  await page.getByRole('checkbox', { name: /south/ }).check();
  await expect(page.getByRole('button', { name: 'Новый запуск' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сформировать заново' })).toBeHidden();
  expect(requests).toHaveLength(1);
});
