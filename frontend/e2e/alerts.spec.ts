import { expect, test, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const api = '**/api/v1/alert-rules';
const recipient = id.replace(/2$/, '3');
const report = id.replace(/2$/, '4');
const group = id.replace(/2$/, '5');
const body = {
  name: 'Ночная смена',
  enabled: true,
  scope: { kind: 'all' },
  events: ['failed', 'partial', 'interrupted', 'recovered'],
  recipient,
  cooldown_minutes: 1,
};
const rule = {
  ...body,
  id,
  actions: { view: true, use: true, edit: true, manage: true },
  revision: 1,
};
const headers = { ETag: '"rule-v1"' };

async function directories(page: Page) {
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items:
          new URL(r.request().url()).searchParams.get('offset') === '1'
            ? [
                {
                  id: recipient,
                  name: 'Дежурный',
                  type: 'email',
                  actions: { view: true, use: true },
                  available: true,
                },
              ]
            : [
                {
                  id: report,
                  name: 'Архив',
                  type: 'smb',
                  actions: { view: true, use: true },
                  available: true,
                },
              ],
      },
    }),
  );
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [{ id: report, name: 'Продажи', title: 'Продажи', archived: false }],
      },
    }),
  );
  await page.route('**/api/v1/groups?purpose=alert', (r) =>
    r.fulfill({ json: { total: 1, items: [{ id: group, name: 'Смена' }] } }),
  );
}

test('@036.17 выбор наборов отделён от отчётов и групп', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await session(page, 'admin');
  await directories(page);
  const dataset = id.replace(/2$/, '6');
  const name = 'Заказы по регионам · ' + 'СводныеДанныеБезПробелов'.repeat(4);
  await page.route('**/api/v1/datasets?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          { id: dataset, name, level: 'view' },
          { id: report, name: 'Только использование', level: 'use' },
        ],
      },
    }),
  );
  const updated = {
    ...body,
    scope: { kind: 'datasets', ids: [dataset] },
    events: ['failed', 'recovered', 'stale', 'timeout', 'quota', 'schema_changed'],
  };
  let saved = false;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toEqual(updated);
      saved = true;
    }
    return r.fulfill(
      saved
        ? { headers: { ETag: '"v2"' }, json: { ...rule, ...updated, revision: 2 } }
        : { headers, json: rule },
    );
  });
  await page.goto('/alert-rules/' + id);
  const scope = page.getByLabel(/^Охват/);
  await scope.selectOption('datasets');
  const orders = page.getByRole('checkbox', { name });
  await orders.check();
  await expect(orders).toHaveCSS('width', '16px');
  await expect(page.getByText('Только использование')).toHaveCount(0);
  await expect(page.getByLabel('Частичный успех')).toHaveCount(0);
  await scope.selectOption('groups');
  await page.getByRole('checkbox', { name: 'Смена', exact: true }).check();
  await scope.selectOption('datasets');
  await expect(orders).toBeChecked();
  for (const label of [
    'Данные устарели',
    'Превышено время выполнения',
    'Превышена квота хранения',
    'Изменилась структура таблиц',
  ])
    await page.getByLabel(label, { exact: true }).check();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(orders).toBeChecked();
  await expect(page.getByLabel('Данные устарели')).toBeChecked();
});

test('@F38 создание, смена охвата, выключение и удаление', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let current = rule;
  let removed = false;
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(api, (r) => {
    expect(r.request().postDataJSON()).toEqual(body);
    return r.fulfill({ status: 201, headers, json: rule });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'DELETE') {
      removed = true;
      return r.fulfill({ status: 204 });
    }
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers.ETag);
      expect(r.request().postDataJSON()).toEqual({
        ...body,
        enabled: false,
        cooldown_minutes: 1440,
      });
      current = { ...rule, enabled: false, cooldown_minutes: 1440, revision: 2 };
    }
    return r.fulfill({ headers, json: current });
  });
  await page.goto('/alert-rules/new');
  await page.getByLabel(/^Имя/).fill(body.name, { timeout: 5000 });
  await page.getByLabel('Включено').check();
  const scope = page.getByLabel(/^Охват/);
  await scope.selectOption('reports');
  await page.getByRole('checkbox', { name: /Продажи/ }).check();
  await scope.selectOption('groups');
  await expect(page.getByRole('checkbox', { name: 'Смена', exact: true })).not.toBeChecked();
  await page.getByRole('checkbox', { name: 'Смена', exact: true }).check();
  await scope.selectOption('all');
  const target = page.getByLabel(/^Получатель/);
  await target.selectOption(recipient);
  await expect(target.locator('option')).not.toContainText(['Архив']);
  for (const name of ['Ошибка', 'Частичный успех', 'Прерывание', 'Восстановление'])
    await page.getByLabel(name, { exact: true }).check();
  const pause = page.getByLabel(/^Пауза/);
  await expect(pause).toHaveValue('15');
  await pause.fill('1');
  await page.getByRole('button', { name: 'Создать правило' }).click();
  await expect(page).toHaveURL('/alert-rules/' + id);
  await page.getByLabel('Включено').uncheck();
  await pause.fill('1440');
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await page.getByRole('button', { name: 'Удалить правило' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  expect(removed).toBe(false);
  await dialog.getByRole('button', { name: 'Удалить правило' }).click();
  await expect(page).toHaveURL('/alert-rules');
  expect(removed).toBe(true);
});

test('@B09 выбор отчётов и групп переживает возврат ко всем отчётам до записи', async ({
  page,
}) => {
  await session(page, 'admin');
  await directories(page);
  const stock = id.replace(/2$/, '6');
  const items = [
    { id: report, name: 'Sales', title: 'Продажи по регионам', archived: false },
    { id: stock, name: 'Stock', title: 'Остатки', archived: true },
  ];
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { total: 2, items } }));
  let current = rule;
  const writes: unknown[] = [];
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      writes.push(r.request().postDataJSON());
      current = { ...rule, ...r.request().postDataJSON(), revision: 2 };
    }
    return r.fulfill({ headers, json: current });
  });
  await page.goto('/alert-rules/' + id);
  const scope = page.getByLabel(/^Охват/);
  const search = page.getByRole('searchbox');
  const sales = page.getByRole('checkbox', { name: /Продажи по регионам.*Sales/ });
  const archived = page.getByRole('checkbox', { name: /Stock.*в архиве/ });
  const team = page.getByRole('checkbox', { name: 'Смена', exact: true });
  const save = page.getByRole('button', { name: 'Сохранить' });
  await scope.selectOption('reports');
  await save.click();
  await expect(page.getByText('Выберите хотя бы один отчёт.', { exact: true })).toBeVisible();
  await expect(scope).toHaveValue('reports');
  for (const query of ['Продажи по регионам', 'sales']) {
    await search.fill(query);
    await expect(sales).toBeVisible();
    await expect(archived).toHaveCount(0);
  }
  await sales.check();
  await expect(page.getByRole('link', { name: /Открыть отчёт.*Sales/ })).toHaveAttribute(
    'href',
    '/reports/' + report,
  );
  await search.press('Enter');
  await search.clear();
  await archived.check();
  await scope.selectOption('groups');
  await team.check();
  await search.fill('Сме');
  const refresh = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refresh;
  await expect(search).toHaveValue('Сме');
  await scope.selectOption('all');
  await expect(save).toBeDisabled();
  await scope.selectOption('groups');
  await expect(team).toBeChecked();
  await scope.selectOption('reports');
  await expect(sales).toBeChecked();
  await expect(archived).toBeChecked();
  await search.fill('нет совпадений');
  await expect(sales).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Убрать.*Sales/ })).toBeVisible();
  await expect(page.getByRole('button', { name: /Убрать.*Stock/ })).toBeVisible();
  await save.click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  expect(writes).toEqual([{ ...body, scope: { kind: 'reports', ids: [report, stock] } }]);
  await scope.selectOption('groups');
  await expect(team).not.toBeChecked();
});

test('@B09 принятие версии сервера сбрасывает скрытый выбор', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let conflict = false;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      conflict = true;
      return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }
    return r.fulfill(
      conflict
        ? { headers: { ETag: '"v2"' }, json: { ...rule, revision: 2 } }
        : { headers, json: rule },
    );
  });
  await page.goto('/alert-rules/' + id);
  const scope = page.getByLabel(/^Охват/);
  const sales = page.getByRole('checkbox', { name: /Продажи/ });
  await scope.selectOption('reports');
  await sales.check();
  await scope.selectOption('groups');
  await page.getByRole('checkbox', { name: 'Смена' }).check();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await page.getByRole('button', { name: 'Принять версию сервера' }).click();
  await expect(scope).toHaveValue('all');
  await scope.selectOption('reports');
  await expect(sales).not.toBeChecked();
});

test('@B09 отзыв доступа не возвращает имя и ссылку и блокирует отправку UUID', async ({
  page,
}) => {
  await session(page, 'admin');
  await directories(page);
  const writes: unknown[] = [];
  const created = { ...rule, scope: { kind: 'groups', ids: [group] } };
  await page.route(api, (r) => {
    writes.push(r.request().postDataJSON().scope);
    return r.fulfill({ status: 201, headers, json: created });
  });
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: created }));
  await page.goto('/alert-rules/new');
  await page.getByLabel(/^Имя/).fill(body.name);
  await page.getByLabel('Ошибка', { exact: true }).check();
  await page.getByLabel(/^Получатель/).selectOption(recipient);
  const scope = page.getByLabel(/^Охват/);
  await scope.selectOption('reports');
  await page.getByRole('checkbox', { name: /Продажи/ }).check();
  await scope.selectOption('groups');
  await page.getByRole('checkbox', { name: 'Смена', exact: true }).check();
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await scope.selectOption('reports');
  await expect(page.getByText(/Недоступный объект/)).toBeVisible();
  await expect(page.getByText(/Продажи/)).toHaveCount(0);
  await expect(page.locator('a[href*="' + report + '"]')).toHaveCount(0);
  const create = page.getByRole('button', { name: 'Создать правило' });
  await expect(create).toBeDisabled();
  await scope.selectOption('groups');
  await create.click();
  await expect(page).toHaveURL('/alert-rules/' + id);
  expect(writes).toEqual([created.scope]);
});

test('@F38 редактор без manage_delivery только читает', async ({ page }) => {
  await session(page);
  await directories(page);
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: rule }));
  await page.goto('/alert-rules/' + id);
  await expect(page.getByLabel(/^Имя/)).toBeDisabled();
  await expect(page.getByRole('button', { name: /Сохранить|Удалить правило/ })).toHaveCount(0);
  await page.goto('/alert-rules/new');
  await expect(page).toHaveURL('/reports');
  await expect(page.getByRole('button', { name: 'Создать правило' })).toHaveCount(0);
});

test('@F38 поиск и активность, возврат к правилу и сброс', async ({ page }) => {
  await session(page);
  await directories(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ headers, json: { ...rule, enabled: false } }),
  );
  await page.route(api + '?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    const enabled = params.get('enabled');
    const filtered = enabled === 'false' && params.get('q') === 'Ноч';
    const items = filtered
      ? [{ ...rule, enabled: false }]
      : enabled === null
        ? [{ ...rule, name: 'Первое' }]
        : [];
    return r.fulfill({ json: { total: enabled === null ? 51 : items.length, items } });
  });
  await page.goto('/alert-rules');
  await page.getByRole('button', { name: 'Далее' }).click();
  await page.getByLabel('Активность').selectOption('true');
  await expect(page.getByText(/ничего не найдено/)).toBeVisible();
  await page.getByRole('searchbox').fill('Ноч');
  const filtered = page.waitForRequest(
    (r) => r.url().includes('enabled=false') && r.url().includes('q='),
  );
  await page.getByLabel('Активность').selectOption('false');
  expect(new URL((await filtered).url()).searchParams.get('offset')).toBe('0');
  const link = page.getByRole('link', { name: body.name });
  await link.click();
  await page.getByRole('button', { name: 'К правилам' }).click();
  await expect(link).toBeFocused();
  await expect(page.getByRole('searchbox')).toHaveValue('Ноч');
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(page.getByRole('link', { name: 'Первое' })).toBeVisible();
});

test('@F38 зритель не запрашивает правила и варианты', async ({ page }) => {
  await session(page, 'viewer');
  const requests: string[] = [];
  page.on('request', (r) => {
    if (/api\/v1\/(alert-rules|recipients|groups)/.test(r.url())) requests.push(r.url());
  });
  await page.goto('/alert-rules/' + id);
  await expect(page).toHaveURL('/reports');
  await expect(page.getByRole('link', { name: 'Оповещения' })).toHaveCount(0);
  expect(requests).toEqual([]);
});

for (const status of [409, 428])
  test('@F38 перенос после ' + status + ' и ошибка поля', async ({ page }) => {
    await session(page, 'admin');
    await directories(page);
    let writes = 0;
    await page.route(api + '/' + id, (r) => {
      if (r.request().method() === 'PUT') {
        writes++;
        if (writes === 1)
          return r.fulfill({
            status,
            json: { error: status === 409 ? 'version_conflict' : 'precondition_required' },
          });
        expect(r.request().headers()['if-match']).toBe('"v2"');
        expect(r.request().postDataJSON()).toEqual({ ...body, name: 'Смена', enabled: false });
        return r.fulfill({
          status: 422,
          json: { error: 'validation_failed', fields: [{ path: '/name', code: 'invalid_name' }] },
        });
      }
      return r.fulfill(
        writes
          ? { headers: { ETag: '"v2"' }, json: { ...rule, enabled: false, revision: 2 } }
          : { headers, json: rule },
      );
    });
    await page.goto('/alert-rules/' + id);
    const name = page.getByLabel(/^Имя/);
    await name.fill('Смена');
    const save = page.getByRole('button', { name: 'Сохранить' });
    await save.click();
    await page.getByRole('button', { name: 'Перенести изменения' }).click();
    await expect(page.getByLabel('Включено')).not.toBeChecked();
    expect(writes).toBe(1);
    await save.click();
    await page.getByRole('button', { name: /^Имя/ }).click();
    await expect(name).toBeFocused();
    await expect(name).toHaveValue('Смена');
    await page.getByRole('button', { name: 'К правилам' }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(name).toHaveValue('Смена');
    expect(writes).toBe(2);
  });

test('@F38 успешное создание видно при ошибке чтения карточки', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let writes = 0;
  await page.route(api, (r) => {
    writes++;
    return r.fulfill({ status: 201, headers, json: { ...rule, ...r.request().postDataJSON() } });
  });
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ status: 500, json: { error: 'internal_error' } }),
  );
  await page.goto('/alert-rules/new');
  await page.getByLabel(/^Имя/).fill(body.name);
  await page.getByLabel('Ошибка', { exact: true }).check();
  await page.getByLabel(/^Получатель/).selectOption(recipient);
  await page.getByRole('button', { name: 'Создать правило' }).click();
  await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toBeVisible();
  await expect(page.getByText('Правило создано.')).toBeVisible();
  expect(writes).toBe(1);
});

async function manyGroups(page: Page) {
  const items = Array.from({ length: 51 }, (_, i) => ({
    id: id.slice(0, -2) + String(i + 1).padStart(2, '0'),
    name: 'Группа ' + (i + 1),
  }));
  await page.route('**/api/v1/groups?purpose=alert', (r) =>
    r.fulfill({ json: { total: items.length, items } }),
  );
  return items;
}

test('@F38 редактор просматривает все выбранные группы без права изменять их', async ({ page }) => {
  await session(page);
  await directories(page);
  const items = await manyGroups(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: { ...rule, scope: { kind: 'groups', ids: items.map((item) => item.id) } },
    }),
  );
  await page.goto('/alert-rules/' + id);
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(page.getByLabel('Группа 51')).toBeDisabled();
  await expect(page.getByRole('option', { name: 'Все отчёты' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /^Убрать/ })).toHaveCount(0);
  await page.getByRole('searchbox').fill('Группа 11');
  await expect(page.getByLabel('Группа 11')).toBeChecked();
});

test('@B09 выбранные группы видны вне страницы и снимаются с клавиатуры по одной', async ({
  page,
}) => {
  await session(page, 'admin');
  await directories(page);
  await manyGroups(page);
  await page.goto('/alert-rules/new');
  await page.getByLabel(/^Охват/).selectOption('groups');
  await page.getByRole('checkbox', { name: 'Группа 1', exact: true }).check();
  await page.getByRole('button', { name: 'Далее' }).click();
  const first = page.getByRole('button', { name: 'Убрать Группа 1', exact: true });
  await expect(first).toBeVisible();
  await page.getByRole('checkbox', { name: 'Группа 51' }).check();
  await page.getByRole('searchbox').fill('нет совпадений');
  await first.press('Enter');
  await expect(page.getByRole('searchbox')).toBeFocused();
  await expect(first).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Убрать Группа 51' })).toBeVisible();
});

test('@B10 выключенное правило защищает получателя до удаления', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let linked = true;
  const disabled = { ...rule, enabled: false };
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: disabled });
    expect(r.request().method()).toBe('DELETE');
    linked = false;
    return r.fulfill({ status: 204 });
  });
  const path = '/recipients/' + recipient;
  await page.route('**/api/v1' + path, (r) => {
    if (r.request().method() === 'DELETE') {
      expect(linked).toBe(false);
      return r.fulfill({ status: 204 });
    }
    const alert_rules = linked ? [{ id, name: rule.name, enabled: false }] : [];
    return r.fulfill({
      headers,
      json: {
        id: recipient,
        name: 'Дежурный',
        type: 'email',
        revision: 1,
        actions: rule.actions,
        email: { dest: ['ops@example.org'], subject: 'Оповещение' },
        usages: { reports: [], alert_rules },
      },
    });
  });
  await page.goto(path);
  const remove = page.getByRole('button', { name: 'Удалить получателя' });
  await expect(remove).toBeDisabled();
  await page.getByRole('link', { name: rule.name }).click();
  await page.getByRole('button', { name: 'Удалить правило' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить правило' }).click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Правило «Ночная смена» удалено' }),
  ).toBeVisible();
  await page.goBack();
  await remove.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить получателя' }).click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Получатель «Дежурный» удалён' }),
  ).toBeVisible();
  await expect(page.getByText(/смена» удалено/)).toHaveCount(0);
});

test('@B10 обрыв удаления правила не подтверждает успех', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let attempts = 0;
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [rule], total: 1 } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: rule });
    attempts++;
    return r.abort();
  });
  await page.goto('/alert-rules');
  await page.getByRole('link', { name: rule.name }).click();
  await page.getByRole('button', { name: 'Удалить правило' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить правило' }).click();
  await expect(page.getByText(/Не удалось получить ответ/)).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('link', { name: rule.name })).toBeVisible();
  await expect(page.getByText(/смена» удалено/)).toHaveCount(0);
  expect(attempts).toBe(1);
});

test('@B10 @F38 удаление последней строки возвращает на предыдущую страницу', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let removed = false;
  await page.route(api + '?*', (r) => {
    const second = new URL(r.request().url()).searchParams.get('offset') === '50';
    const items = second ? (removed ? [] : [rule]) : [{ ...rule, id: group, name: 'Первое' }];
    return r.fulfill({ json: { items, total: removed ? 50 : 51 } });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'DELETE') {
      removed = true;
      return r.fulfill({ status: 204 });
    }
    return r.fulfill({ headers, json: rule });
  });
  await page.goto('/alert-rules');
  await page.getByLabel('Активность').selectOption('true');
  await page.getByRole('button', { name: 'Далее' }).click();
  await page.getByRole('link', { name: body.name }).click();
  await page.getByRole('button', { name: 'Удалить правило' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить правило' }).click();
  await expect(page.getByRole('link', { name: 'Первое' })).toBeVisible();
  await expect(page.getByLabel('Активность')).toHaveValue('true');
  await expect(page.getByRole('searchbox')).toBeFocused();
  const notice = page.getByRole('status').filter({ hasText: 'Правило «Ночная смена» удалено' });
  await expect(notice).toBeVisible();
  expect(removed).toBe(true);
  await page.getByRole('link', { name: 'Первое' }).click();
  await page.goBack();
  await expect(page.getByRole('link', { name: 'Первое' })).toBeVisible();
  await expect(notice).toHaveCount(0);
});

test('@F38 Enter в поиске групп не сохраняет правки', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  await manyGroups(page);
  let writes = 0;
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') writes++;
    return r.fulfill({ headers, json: { ...rule, scope: { kind: 'groups', ids: [id] } } });
  });
  await page.goto('/alert-rules/' + id);
  await page.getByLabel(/^Имя/).fill('Проверка');
  const search = page.getByRole('searchbox');
  await search.fill('Группа 37');
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeEnabled();
  await search.press('Enter');
  await page.getByLabel('Группа 37').check();
  await expect(page.getByLabel(/^Имя/)).toHaveValue('Проверка');
  expect(writes).toBe(0);
});

test('@F38 проверка сессии не отменяет обновление сохранённой ревизии', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  let saved = false;
  let delay = true;
  const updated = { ...rule, name: 'Новая смена', revision: 2 };
  await page.route(api + '/' + id, async (r) => {
    if (r.request().method() === 'PUT') saved = true;
    else if (saved && delay) {
      delay = false;
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await r.abort();
      return;
    }
    await r.fulfill({ headers, json: saved ? updated : rule });
  });
  await page.goto('/alert-rules/' + id);
  await page.getByLabel(/^Имя/).fill(updated.name);
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(page.getByLabel(/^Имя/)).toBeEnabled();
  await expect(page.getByLabel(/^Имя/)).toHaveValue(updated.name);
  expect(delay).toBe(false);
});

test('@B07 № 096 активность правила, причина приостановки и возврат после смены прав', async ({
  page,
}) => {
  await session(page, 'admin');
  const name = 'Дежурство · Сбой и восстановление';
  const issue = { reason: 'chat_disabled', chat_id: group };
  const current = { ...rule, name, delivery_issue: issue };
  let restricted = false;
  let available = false;
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [current], total: 1 } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toEqual({ ...body, name, cooldown_minutes: 22 });
      current.cooldown_minutes = 22;
      current.revision++;
    }
    return r.fulfill({ headers: { ETag: '"rule-v' + current.revision + '"' }, json: current });
  });
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          {
            id: recipient,
            name: 'Дежурная смена · Демо',
            type: 'tg',
            actions: { use: true, view: !restricted },
            available,
            delivery_issue: available ? undefined : restricted ? { reason: 'unavailable' } : issue,
          },
        ],
      },
    }),
  );
  await page.goto('/alert-rules');
  const row = page.getByRole('row').filter({ hasText: name });
  await expect(row).toContainText('включено');
  await expect(row).toContainText('Отправка приостановлена. Рассылка в чат запрещена.');
  const link = page.getByRole('link', { name: 'Открыть чат' });
  await expect(link).toHaveAttribute('href', '/chats/' + group);
  await page.getByRole('link', { name }).click();
  const pause = page.getByLabel(/^Пауза/);
  await pause.fill('22');
  await expect(link).toBeVisible();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(page.getByText(/Рассылка в чат запрещена/)).toBeVisible();
  await pause.fill('33');
  const refresh = () => page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  restricted = true;
  await refresh();
  await expect(link).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Открыть получателя' })).toHaveCount(0);
  await expect(page.getByText(/Рассылка в чат запрещена/)).toHaveCount(0);
  await expect(page.getByText(/Отправка приостановлена/)).toBeVisible();
  available = true;
  current.revision++;
  await refresh();
  await expect(page.getByRole('button', { name: 'Перенести изменения' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сохранить' })).toBeDisabled();
  await expect(page.getByText(/Отправка приостановлена/)).toHaveCount(0);
  await expect(page.getByLabel(/^Получатель/)).toHaveValue(recipient);
  await expect(page.getByLabel('Включено')).toBeChecked();
  await expect(pause).toHaveValue('33');
});

test('@B07 № 096 правило без права назначения сохраняет предупреждение из карточки', async ({
  page,
}) => {
  await session(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      headers,
      json: { ...rule, recipient: undefined, delivery_issue: { reason: 'unavailable' } },
    }),
  );
  await page.route('**/api/v1/recipients?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await page.goto('/alert-rules/' + id);
  await expect(page.getByText('Отправка приостановлена.')).toBeVisible();
  await expect(page.getByRole('link', { name: /Открыть (чат|получателя)/ })).toHaveCount(0);
  await expect(page.getByLabel(/^Получатель/)).toHaveValue('');
});

test('@040.31 правило панели сохраняется и отключается с прежним условием', async ({ page }) => {
  await session(page, 'admin');
  await directories(page);
  const scope = {
    kind: 'panel',
    ids: [report],
    panel: {
      id: 'sales',
      column: 'total',
      operator: 'lt',
      threshold: -2.5,
      duration_minutes: 10,
      cron_id: group,
    },
  };
  const input = {
    ...body,
    scope,
    events: ['threshold', 'no_data', 'recovered'],
    cooldown_minutes: 15,
  };
  let attempt = 0;
  await page.route('**/api/v1/dashboards/' + report + '/view', (r) => {
    expect(r.request().postDataJSON()).toEqual({ panels: ['sales'] });
    if (!attempt++) return r.fulfill({ status: 422, json: {} });
    return r.fulfill({
      json: {
        name: 'Продажи',
        titles: { sales: 'Остатки' },
        panels: {
          sales: {
            data: {
              columns: [
                { name: 'name', type: 'string' },
                { name: 'total', type: 'number' },
              ],
              rows: [],
            },
          },
        },
      },
    });
  });
  await page.route('**/api/v1/crons?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [{ id: group, name: 'Раз в пять минут', enabled: true, actions: { use: true } }],
      },
    }),
  );
  let revision = 1;
  await page.route(api, (r) => {
    expect(r.request().postDataJSON()).toEqual(input);
    return r.fulfill({ status: 201, headers, json: { ...rule, ...input } });
  });
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toEqual({ ...input, enabled: false });
      revision++;
    }
    return r.fulfill({
      headers: { ETag: '"v' + revision + '"' },
      json: { ...rule, ...input, revision, enabled: revision === 1 },
    });
  });
  await page.goto('/alert-rules/new?dashboard=' + report + '&panel=sales');
  await page.getByRole('button', { name: 'Повторить загрузку' }).click();
  await expect(page.getByRole('link', { name: 'Продажи · Остатки' })).toHaveAttribute(
    'href',
    '/dashboards/' + report + '?panel=sales',
  );
  await page.getByLabel(/^Имя/).fill(body.name);
  await page.getByLabel('Включено').check();
  const columns = page.getByLabel(/^Колонка/);
  await expect(columns.locator('option')).toHaveCount(2);
  await columns.selectOption('total');
  await columns.press('Tab');
  await expect(page.getByLabel(/^Условие/)).toBeFocused();
  await page.getByLabel(/^Условие/).selectOption('lt');
  await page.getByLabel(/^Длительность/).fill('10');
  await page.getByLabel(/^Расписание проверки/).selectOption(group);
  for (const name of ['Выход за порог', 'Нет данных', 'Восстановление'])
    await page.getByLabel(name, { exact: true }).check();
  await page.getByLabel(/^Получатель/).selectOption(recipient);
  const create = page.getByRole('button', { name: 'Создать правило' });
  await create.click();
  await expect(page.getByText('Введите числовой порог.', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Охват · Введите числовой порог.' }).click();
  await expect(page.getByLabel(/^Порог/)).toBeFocused();
  await page.getByLabel(/^Порог/).fill('-2.5');
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    for (const width of [1920, 1280, 768, 360]) {
      await page.setViewportSize({ width, height: 900 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({ path: '/tmp/panel31' + theme + width + '.png', fullPage: true });
    }
  }
  await create.click();
  await expect(page.getByText('Ревизия 1')).toBeVisible();
  await expect(page.getByLabel(/^Порог/)).toHaveValue('-2.5');
  await page.getByLabel('Включено').uncheck();
  await page.getByRole('button', { name: 'Сохранить' }).click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(page.getByLabel('Включено')).not.toBeChecked();
});
