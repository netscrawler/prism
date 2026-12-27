import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const api = '**/api/v1/crons';
const input = {
  name: 'Утро',
  cron: '0 9 * * *',
  enabled: true,
  description: 'Смена',
};
const scheduler = { desired_revision: 2, applied_revision: 2, state: 'applied' };
const cron = {
  ...input,
  id,
  actions: { view: true, use: true, edit: true, manage: true },
  revision: 1,
  scheduler,
  usages: { reports: [] },
  next_runs: [
    '2026-03-28T23:30:00Z',
    '2026-03-29T00:30:00Z',
    '2026-03-29T01:30:00Z',
    '2026-03-29T02:30:00Z',
    '2026-03-29T03:30:00Z',
  ],
};
const headers = { ETag: '"cron-v1"' };

test.beforeEach(async ({ page }) => {
  await page.route(api + '/preview', (route) => route.fulfill({ json: { next_runs: [] } }));
});

test('@R23 запуск по будням и ручная правка времени', async ({ page }) => {
  await session(page, 'admin');
  let current = { ...cron, description: null, enabled: false, cron: '30 9 * * 1-5' };
  await page.route(api, (route) => {
    expect(route.request().postDataJSON()).toEqual({
      ...input,
      description: null,
      enabled: false,
      cron: current.cron,
    });
    return route.fulfill({ status: 201, json: current });
  });
  await page.route(api + '/' + id, (route) => {
    if (route.request().method() === 'PUT') {
      expect(route.request().postDataJSON().cron).toBe('0 0 * * 0,3');
      current = { ...current, cron: '0 0 * * 0,3', revision: 2 };
    }
    return route.fulfill({ headers, json: current });
  });
  await page.goto('/crons/new');
  await page.getByLabel('Имя', { exact: true }).fill(input.name);
  const frequency = page.getByLabel('Периодичность');
  const time = page.getByLabel('Время запуска');
  const expression = page.getByLabel('Выражение cron');
  await expect(frequency).toBeVisible();
  await frequency.selectOption({ label: 'По будням' });
  await expect(expression).toHaveValue('');
  await time.fill('09:00');
  await expect(expression).toHaveValue('0 9 * * 1-5');
  await expression.fill('30 9 * * 1-5');
  await expect(time).toHaveValue('09:30');
  await page.getByRole('button', { name: 'Создать расписание' }).click();
  await expect(page).toHaveURL('/crons/' + id);
  await page.reload();
  await expect(frequency).toHaveValue('1-5');
  await expect(time).toHaveValue('09:30');

  await expression.fill('0 0 * * *');
  await expect(time).toHaveValue('00:00');
  await frequency.selectOption({ label: 'По дням недели' });
  const save = page.getByRole('button', { name: 'Сохранить' });
  await expect(save).toBeDisabled();
  const sunday = page.getByRole('button', { name: 'Воскресенье' });
  const wednesday = page.getByRole('button', { name: 'Среда' });
  await wednesday.click();
  await sunday.click();
  await expect(expression).toHaveValue('0 0 * * 0,3');
  await time.fill('');
  await expect(save).toBeDisabled();
  await page.getByRole('button', { name: 'Отменить выбор' }).click();
  await save.click();
  await expect(page.getByText('Версия расписания 2', { exact: true })).toBeVisible();
  await page.reload();
  await expect(sunday).toHaveAttribute('aria-pressed', 'true');
  await expect(wednesday).toHaveAttribute('aria-pressed', 'true');
});

test('@R23 сложное выражение сохраняется дословно, ошибку можно исправить вручную', async ({
  page,
}) => {
  await session(page, 'admin');
  let current = { ...cron, cron: '*/15  8-18 * * 1-5' };
  await page.route(api + '/' + id, (route) => {
    if (route.request().method() === 'PUT') {
      expect(route.request().postDataJSON()).toEqual({
        ...input,
        cron: current.cron,
        description: 'Новое',
      });
      current = { ...current, revision: 2, description: 'Новое' };
    }
    return route.fulfill({ headers, json: current });
  });
  await page.goto('/crons/' + id);
  const time = page.getByLabel('Время запуска');
  const expression = page.getByLabel('Выражение cron');
  const mode = page.getByLabel('Режим запуска');
  await expect(mode).toHaveValue('interval');
  await mode.selectOption('time');
  await expect(time).toHaveValue('');
  await page.getByLabel('Описание').fill('Новое');
  await time.focus();
  await page.keyboard.press('1');
  await page.keyboard.press('2');
  await time.press('Tab');
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
  await expression.fill('*/20 8-18 * * 1-5');
  await expect(page.getByLabel('Интервал, минут')).toHaveValue('20');
  await expression.fill(current.cron);
  await mode.selectOption('time');
  await expect(expression).toHaveValue(current.cron);
  await page.getByRole('button', { name: 'Отменить выбор' }).click();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Версия расписания 2', { exact: true })).toBeVisible();
  await expression.fill('0 9 * * *');
  await expect(time).toHaveValue('09:00');
  await expression.fill('0 9 * *');
  await expect(time).toHaveValue('');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(expression).toHaveValue('0 9 * *');
  await expression.fill('5 9 * * *');
  await expect(time).toHaveValue('09:05');
});

test('@R23 редактор без права управления видит дни и время только для чтения', async ({ page }) => {
  await session(page);
  await page.route(api + '/' + id, (route) =>
    route.fulfill({ headers, json: { ...cron, cron: '0 9 * * 0' } }),
  );
  await page.goto('/crons/' + id);
  await expect(page.getByLabel('Периодичность')).toBeDisabled();
  await expect(page.getByLabel('Время запуска')).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Воскресенье' })).toBeDisabled();
  await expect(page.getByLabel('Выражение cron')).toHaveAttribute('readonly', '');
});

test('@F37 смена активности, переход времени и задержка без повторного PUT', async ({ page }) => {
  await session(page, 'admin', 'Europe/Berlin');
  let writes = 0,
    reads = 0;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers.ETag);
      expect(r.request().postDataJSON()).toEqual({ ...input, enabled: false });
      writes++;
    } else reads++;
    return r.fulfill({
      headers,
      json: writes
        ? {
            ...cron,
            enabled: false,
            scheduler: { ...scheduler, desired_revision: 5, state: 'pending' },
          }
        : cron,
    });
  });
  await page.goto('/crons/' + id);
  await expect(page.locator('time')).toHaveCount(5);
  await expect(page.locator('time').nth(1)).toContainText('01:30');
  await expect(page.locator('time').nth(2)).toContainText('03:30');
  await page.getByLabel('Активность').selectOption('false');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ожидаем применения')).toBeVisible();
  await expect(page.getByText(/применение задерживается/i)).toBeVisible({ timeout: 8500 });
  await expect(page.getByText('Версия расписания 1')).toBeVisible();
  await page.getByRole('link', { name: 'Диагностика планировщика' }).click();
  await expect(page).toHaveURL(/\/system$/);
  expect(writes).toBe(1);
  expect(reads).toBeGreaterThan(2);
});

test('@F37 создание, серверная ошибка выражения и переключение активности', async ({ page }) => {
  await session(page, 'admin');
  let current = { ...cron, enabled: false };
  await page.route(api, (r) => {
    const body = r.request().postDataJSON();
    if (body.cron === '60 9 * * *')
      return r.fulfill({
        status: 422,
        json: { error: 'validation_failed', fields: [{ path: '/cron', code: 'invalid' }] },
      });
    expect(body).toEqual({ ...input, enabled: false });
    return r.fulfill({ status: 201, json: current });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toEqual({ ...input, enabled: !current.enabled });
      current = { ...current, enabled: !current.enabled, revision: current.revision + 1 };
    }
    return r.fulfill({ headers, json: current });
  });
  await page.goto('/crons/new');
  await page.getByLabel('Имя', { exact: true }).fill(input.name);
  await page.getByLabel('Описание').fill(input.description);
  await expect(page.getByLabel('Событие')).toHaveCount(0);
  const expression = page.getByLabel('Выражение cron');
  await expression.fill('60 9 * * *');
  const create = page.getByRole('button', { name: 'Создать расписание' });
  await create.click();
  await page.getByRole('button', { name: /Проверьте значения/ }).click();
  await expect(expression).toBeFocused();
  await expression.fill(input.cron);
  await create.click();
  await expect(page.getByLabel('Имя', { exact: true })).toHaveAttribute('readonly', '');
  for (const enabled of [true, false]) {
    await page.getByLabel('Активность').selectOption(String(enabled));
    await page.getByRole('button', { name: 'Сохранить' }).click();
    await expect(
      page.getByText('Версия расписания ' + (enabled ? 2 : 3), { exact: true }),
    ).toBeVisible();
  }
});

test('@F37 при конфликте ввод переносится вручную на свежую версию', async ({ page }) => {
  await session(page, 'admin');
  let writes = 0;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      if (++writes === 1) return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      expect(r.request().headers()['if-match']).toBe('"new"');
      expect(r.request().postDataJSON()).toEqual({
        ...input,
        enabled: false,
        description: 'Новое',
      });
    }
    return r.fulfill({
      headers: writes ? { ETag: '"new"' } : headers,
      json: {
        ...cron,
        enabled: !writes,
        description: writes === 2 ? 'Новое' : input.description,
        usages: { reports: [{ id, name: 'Итоги', archived: true }] },
        affected_reports: writes === 2 ? [{ id, name: 'Итоги', archived: true }] : undefined,
      },
    });
  });
  await page.goto('/crons/' + id);
  await page.getByLabel('Описание').fill('Новое');
  const save = page.getByRole('button', { name: 'Сохранить' });
  await save.click();
  await page.getByRole('button', { name: 'Перенести изменения' }).click();
  expect(writes).toBe(1);
  await save.click();
  await expect(page.getByRole('link', { name: 'Итоги' })).toBeVisible();
  expect(writes).toBe(2);
});

test('@F37 проверка применения не изменяет новую правку и её ETag', async ({ page }) => {
  await session(page, 'admin');
  let reads = 0;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers.ETag);
      return r.fulfill({ json: { ...cron, revision: 2, description: 'Ввод' } });
    }
    reads++;
    return r.fulfill({
      headers: reads === 1 ? headers : { ETag: '"new"' },
      json: {
        ...cron,
        description: reads === 1 ? 'Смена' : 'Другое',
        scheduler: reads === 1 ? { ...scheduler, state: 'error', applied_revision: 1 } : scheduler,
      },
    });
  });
  await page.goto('/crons/' + id);
  await page.getByLabel('Описание').fill('Ввод');
  await page.getByRole('button', { name: 'Проверить применение' }).click();
  await expect(page.getByText('Применено', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Описание')).toHaveValue('Ввод');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Расписание сохранено.')).toBeVisible();
});

test('@F37 удаление, проверка ревизий через оставшееся расписание', async ({ page }) => {
  await session(page, 'admin');
  let deletes = 0;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: cron });
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    deletes++;
    return r.fulfill({
      status: 204,
      headers: { 'X-Scheduler-Desired-Revision': '4', 'X-Scheduler-Applied-Revision': '3' },
    });
  });
  await page.route(api + '?*', (r) =>
    r.fulfill({
      json: {
        items: [
          {
            ...cron,
            name: 'Вечер',
            scheduler: { ...scheduler, desired_revision: 4, applied_revision: 4 },
          },
        ],
        total: 1,
      },
    }),
  );
  await page.goto('/crons/' + id);
  await page.getByRole('button', { name: 'Удалить расписание' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await dialog.getByRole('button', { name: 'Удалить расписание' }).click();
  await expect(page.getByText('Расписание удалено.')).toBeVisible();
  await page.getByText('Ревизии планировщика').click();
  await expect(page.getByText(/Применена 4/)).toBeVisible();
  expect(deletes).toBe(1);
});

test('@F37 зритель не получает расписание по прямой ссылке', async ({ page }) => {
  await session(page, 'viewer');
  let reads = 0;
  await page.route(api + '**', (r) => {
    reads++;
    return r.abort();
  });
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/crons/' + id);
  await expect(page).toHaveURL(/\/reports$/);
  await expect(page.getByRole('link', { name: 'Расписания' })).toHaveCount(0);
  expect(reads).toBe(0);
});

test('@F37 осенью местное время повторяется, UTC различается, удаление блокирует отчёт', async ({
  page,
}) => {
  await session(page, 'admin', 'Europe/Berlin');
  await page.route(api + '/' + id, (r) =>
    r.request().method() === 'GET'
      ? r.fulfill({
          headers,
          json: { ...cron, next_runs: ['2026-10-25T00:30:00Z', '2026-10-25T01:30:00Z'] },
        })
      : r.fulfill({
          status: 409,
          json: {
            error: 'resource_in_use',
            dependencies: [{ type: 'report', id }],
            truncated: true,
          },
        }),
  );
  await page.goto('/crons/' + id);
  await expect(page.locator('time')).toHaveText([/02:30.*UTC.*00:30/s, /02:30.*UTC.*01:30/s]);
  await page.getByRole('button', { name: 'Удалить расписание' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить расписание' }).click();
  await expect(page.getByText('Показаны не все зависимости.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Отчёт ' + id })).toHaveAttribute(
    'href',
    '/reports/' + id + '/edit',
  );
});

test('@F37 успешное создание видно при недоступном GET', async ({ page }) => {
  await session(page, 'admin');
  await page.route(api, (r) =>
    r.fulfill({
      status: 201,
      json: { ...cron, scheduler: { ...scheduler, desired_revision: 3, state: 'pending' } },
    }),
  );
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ status: 503, json: { error: 'internal_error' } }),
  );
  await page.goto('/crons/new');
  await page.getByLabel('Имя', { exact: true }).fill(input.name);
  await page.getByLabel('Выражение cron').fill(input.cron);
  await page.getByRole('button', { name: 'Создать расписание' }).click();
  await expect(page.getByText('Расписание создано.')).toBeVisible();
  await expect(page.getByText('Ожидаем применения')).toBeVisible();
  await expect(page.getByText('Применение задерживается')).toBeVisible({ timeout: 8000 });
});

test('@F37 отключение старого расписания без смены имени, пустой прогноз', async ({ page }) => {
  await session(page, 'admin');
  const old = { ...cron, name: ' Смена ', next_runs: [] };
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT')
      expect(r.request().postDataJSON()).toEqual({ ...input, name: old.name, enabled: false });
    return r.fulfill({ headers, json: old });
  });
  await page.goto('/crons/' + id);
  await expect(page.getByText('Нет ближайших срабатываний.')).toBeVisible();
  await page.getByLabel('Активность').selectOption('false');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Расписание сохранено.')).toBeVisible();
});

test('@F37 редактор не получает ссылку на диагностику при ошибке', async ({ page }) => {
  await session(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: {
        ...cron,
        scheduler: { ...scheduler, state: 'error', desired_revision: 5, applied_revision: 1 },
      },
    }),
  );
  await page.goto('/crons/' + id);
  await expect(page.getByText('Версия расписания 1')).toBeVisible();
  await expect(page.getByText('Ошибка применения')).toBeVisible();
  await expect(page.getByText('Передайте администратору ревизии планировщика.')).toBeVisible();
  await expect(page.locator('a[href="/system"]')).toHaveCount(0);
});

test('@B06 правка скрывает сохранённые даты и игнорирует запоздалый ответ', async ({ page }) => {
  await session(page, 'admin');
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: cron }));
  const monday = '30 10 * * 1';
  const daily = '45 18 * * *';
  let release!: () => void;
  const late = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(api + '/preview', async (r) => {
    const body = r.request().postDataJSON();
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    if (body.cron === monday) await late;
    else expect(body).toEqual({ cron: daily });
    await r.fulfill({
      json: { next_runs: body.cron === monday ? cron.next_runs : ['2026-03-30T15:45:00Z'] },
    });
  });
  await page.goto('/crons/' + id);
  await expect(page.locator('time')).toHaveCount(5);
  const field = page.getByLabel('Выражение cron');
  const sent = page.waitForRequest('**/crons/preview', { timeout: 5000 });
  await field.fill(monday);
  await sent;
  await expect(page.locator('time')).toHaveCount(0);
  await field.fill(daily);
  await expect(page.locator('time')).toContainText('18:45');
  release();
  await expect(page.locator('time')).toHaveAttribute('datetime', '2026-03-30T15:45:00Z');
  await field.fill('45 18 * *');
  await expect(page.locator('time')).toHaveCount(0);
});

test('@B06 проверка до создания различает ошибки даты и запроса', async ({ page }) => {
  await session(page, 'admin');
  await page.route(api + '/preview', (r) =>
    r.request().postDataJSON().cron === '0 8 31 2 *'
      ? r.fulfill({
          status: 422,
          json: {
            error: 'validation_failed',
            fields: [{ path: '/cron', code: 'impossible_date' }],
          },
        })
      : r.abort(),
  );
  await page.goto('/crons/new');
  const field = page.getByLabel('Выражение cron');
  await field.fill('0 8 31 2 *');
  await expect(field).toHaveAccessibleDescription(/Измените день месяца или месяц/);
  await page.context().setOffline(true);
  await field.fill('0 8 29 2 *');
  await expect(page.getByText(/Не удалось рассчитать/)).toBeVisible();
  await expect(field).toHaveValue('0 8 29 2 *');
});

test('@B06 версия расписания не меняется при применении общей ревизии', async ({ page }) => {
  await session(page, 'admin');
  let reads = 0;
  await page.route(api + '/' + id, (r) => {
    const applied = ++reads > 2;
    return r.fulfill({
      headers,
      json: {
        ...cron,
        scheduler: {
          state: applied ? 'applied' : 'pending',
          desired_revision: 5,
          applied_revision: applied ? 5 : 4,
        },
      },
    });
  });
  await page.goto('/crons/' + id);
  const version = page.getByText('Версия расписания 1', { exact: true });
  await expect(version).toBeVisible();
  await expect(page.getByText('Ожидаем применения')).toBeVisible();
  await expect(page.getByText(/Требуемая ревизия 5/)).toBeHidden();
  await page.getByText('Ревизии планировщика').click();
  await expect(page.getByText(/Требуемая ревизия 5.*Применена 5/)).toBeVisible();
  await expect(page.getByText('Применено', { exact: true })).toBeVisible();
  await expect(version).toBeVisible();
});

test('@B06 два одинаковых местных времени различимы по UTC, пустой ответ убирает оба', async ({
  page,
}) => {
  await session(page, 'admin', 'Europe/Berlin');
  await page.route(api + '/preview', (r) =>
    r.fulfill({
      json: {
        next_runs:
          r.request().postDataJSON().cron === '30 2 * * *'
            ? ['2026-10-25T00:30:00Z', '2026-10-25T01:30:00Z']
            : [],
      },
    }),
  );
  await page.goto('/crons/new');
  const field = page.getByLabel('Выражение cron');
  await field.fill('30 2 * * *');
  await expect(page.locator('time')).toHaveText([/02:30.*UTC.*00:30/, /02:30.*UTC.*01:30/]);
  await field.fill('30 3 * * *');
  await expect(page.getByText('Нет ближайших срабатываний.')).toBeVisible();
  await expect(page.locator('time')).toHaveCount(0);
});
