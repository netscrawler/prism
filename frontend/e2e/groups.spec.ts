import { ownerRights, readerRights } from './report-rights';
import { accountLink } from './account-menu';
import { expect, test, type Page, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/users?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
});

const api = '**/api/v1/groups';
const group = {
  id,
  name: 'Север',
  description: '',
  revision: 1,
  created_at: '2026-01-01T10:00:00Z',
};
const path = '/groups/' + id;
const headers = { ETag: '"group-original"' };

async function confirmDelete(page: Page) {
  await page.getByRole('button', { name: 'Удалить группу' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить группу' }).click();
}

test('@G13 № 064 @F40 назначения переживают смену регистра, удаление отзывает последний доступ', async ({
  page,
  context,
}) => {
  await session(page, 'admin');
  const user = {
    id: id.slice(0, -1) + '3',
    login: 'boris',
    display_name: 'Борис',
    email: 'boris@example.org',
    source: 'local',
    role: 'viewer',
    permissions: [],
    groups: [] as (typeof group)[],
    disabled: false,
    locked: false,
    telegram_linked: false,
    last_login_at: null,
    created_at: group.created_at,
    revision: 1,
  };
  const report = {
    id,
    ...ownerRights,
    dsl: { schema_version: 2, name: 'sales', title: 'Продажи', active: true, nodes: [] },
    active: true,
    archived: false,
    version: 3,
    revision: 7,
    access: { all: false, groups: [] as string[] },
  };
  let items: (typeof group)[] = [];
  let deletes = 0;
  await page.route(api + '?purpose=alert', (r) => r.fulfill({ json: { items } }));
  await page.route(api, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ json: { items } });
    expect(r.request().method()).toBe('POST');
    expect(r.request().postDataJSON()).toEqual({ name: group.name });
    items = [group];
    return r.fulfill({ status: 201, json: group });
  });
  await page.route(api + '/' + id, (r) => {
    const req = r.request();
    if (req.method() === 'DELETE') {
      deletes++;
      expect(req.headers()['x-csrf-token']).toBe('csrf');
      items = [];
      user.groups = [];
      user.revision++;
      report.access.groups = [];
      report.revision++;
      return r.fulfill({ status: 204 });
    }
    if (req.method() === 'PUT') {
      expect(req.headers()['if-match']).toBe(headers.ETag);
      expect(req.postDataJSON()).toEqual({ name: 'СЕВЕР' });
      items = [{ ...group, name: 'СЕВЕР', revision: 2 }];
      if (user.groups.length) user.groups = items;
    }
    return r.fulfill({
      headers: items[0] === group ? headers : { ETag: '"next"' },
      json: items[0],
    });
  });
  await page.route('**/api/v1/users?*', (r) => r.fulfill({ json: { items: [user], total: 1 } }));
  await page.route('**/api/v1/users/*/tokens', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/users/' + user.id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON().groups).toEqual([id]);
      user.groups = items;
      user.revision++;
    }
    return r.fulfill({ headers: { ETag: '"user-' + user.revision + '"' }, json: user });
  });
  await page.route('**/api/v1/reports?*', (r) => {
    const row = {
      id,
      name: 'sales',
      title: 'Продажи',
      active: true,
      archived: false,
      ...report.access,
      ...ownerRights,
      updated_at: group.created_at,
    };
    return r.fulfill({ json: { items: [row], total: 1 } });
  });
  await page.route(/\/api\/v1\/(alert-rules|recipients)\?/, (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  await page.route(/\/api\/v1\/reports\/[^/]+(\/access)?$/, (r) => {
    if (r.request().method() === 'PUT') {
      report.access.groups = r.request().postDataJSON().group_ids;
      report.revision++;
      return r.fulfill({ status: 204 });
    }
    const empty = { view: false, use: false, edit: false };
    if (r.request().url().endsWith('/access'))
      return r.fulfill({
        headers: { ETag: '"report-' + report.revision + '"' },
        json: {
          owner_id: id,
          owner: { view: true, use: true, edit: true },
          groups: { ...empty, view: true },
          everyone: empty,
          group_ids: report.access.groups,
          available_groups: items,
          available_owners: [{ id, name: 'Анна' }],
        },
      });
    return r.fulfill({ headers: { ETag: '"report-' + report.revision + '"' }, json: report });
  });
  await page.goto('/groups');
  await page.getByRole('link', { name: 'Создать группу' }).click({ timeout: 5000 });
  const input = page.getByLabel('Имя группы');
  await input.fill('  Север  ');
  await page.getByRole('button', { name: 'Создать группу' }).click();
  await expect(page).toHaveURL(path);
  const main = page.getByRole('main');
  await expect(main.getByRole('link', { name: 'Отчёты' })).toHaveAttribute('href', '/reports');
  await main.getByRole('link', { name: 'Учётные записи' }).click();
  await page.getByRole('link', { name: 'boris' }).click();
  await page.getByLabel('Север').check();
  const save = page.getByRole('button', { name: 'Сохранить', exact: true });
  await save.click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();

  const nav = page.getByRole('navigation', { name: 'Навигация кабинета' });
  async function access() {
    await nav.getByRole('link', { name: 'В рабочую область', exact: true }).click();
    await page.getByRole('link', { name: /Продажи/ }).click();
    await page.getByRole('button', { name: 'Редактировать', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Доступ', exact: true }).click();
  }
  async function alerts() {
    await page.getByRole('button', { name: 'Развернуть меню' }).click();
    await nav.getByRole('link', { name: 'Оповещения' }).click();
    await page.getByRole('link', { name: 'Создать правило' }).click();
    await page.getByLabel(/^Охват/).selectOption('groups');
  }
  await access();
  await page.getByLabel('Север').check();
  await page.getByRole('button', { name: 'Сохранить доступ' }).click();
  await expect(page.getByText(/Ревизия 8/)).toBeVisible();
  expect(report.access).toEqual({ all: false, groups: [id] });
  await alerts();
  await expect(page.getByLabel('Север', { exact: true })).toBeVisible();
  await page.getByLabel(/^Охват/).selectOption('all');
  await accountLink(page, 'Группы доступа');
  await page.getByRole('link', { name: 'Север', exact: true }).click();
  await input.fill('СЕВЕР');
  await save.click();
  await expect(page.getByText(/Ревизия 2/)).toBeVisible();
  await expect(page).toHaveURL(path);
  const viewer = await context.newPage();
  await session(viewer, 'viewer');
  await viewer.route('**/api/v1/reports?*', (r) => {
    const allowed =
      report.access.all ||
      report.access.groups.some((g) => user.groups.some((member) => member.id === g));
    const rows = allowed
      ? [{ ...readerRights, id, name: 'sales', title: 'Продажи', active: true, uses_period: false }]
      : [];
    return r.fulfill({ json: { items: rows, total: rows.length } });
  });
  await viewer.goto('/reports');
  const sales = viewer.getByRole('link', { name: /Продажи/ });
  await expect(sales).toBeVisible();
  await page.bringToFront();

  const renamed = page.getByLabel('СЕВЕР', { exact: true });
  await main.getByRole('link', { name: 'Учётные записи' }).click();
  await page.getByRole('link', { name: 'boris' }).click();
  await expect(renamed).toBeChecked();
  await access();
  await expect(renamed).toBeChecked();
  await alerts();
  await expect(renamed).toBeVisible();
  await page.getByLabel(/^Охват/).selectOption('all');
  await accountLink(page, 'Группы доступа');
  await page.getByRole('link', { name: 'СЕВЕР', exact: true }).click();
  const remove = page.getByRole('button', { name: 'Удалить группу' });
  await remove.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('СЕВЕР');
  await expect(dialog).toContainText(/учётных записей.*отчётов.*LDAP/);
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(remove).toBeFocused();
  expect(deletes).toBe(0);
  await confirmDelete(page);
  await expect(page).toHaveURL('/groups');
  await expect(page.getByText('Групп пока нет.')).toBeVisible();
  expect(deletes).toBe(1);
  await accountLink(page, 'Учётные записи');
  await page.getByRole('link', { name: 'boris' }).click();
  await expect(page.getByText('Ревизия 3')).toBeVisible();
  await expect(page.getByText('Нет доступных групп.')).toBeVisible();
  await expect(renamed).toHaveCount(0);
  await access();
  await expect(page.getByText(/Ревизия 9/)).toBeVisible();
  await expect(page.getByLabel('Все пользователи · Просматривать')).not.toBeChecked();
  await expect(page.getByText('Нет доступных групп.')).toBeVisible();
  await expect(renamed).toHaveCount(0);
  await alerts();
  await expect(page.getByText(/Нет доступных вариантов/)).toBeVisible();
  await expect(renamed).toHaveCount(0);
  await viewer.reload();
  await expect(viewer.getByText('Нет доступных отчётов.')).toBeVisible();
  await expect(sales).toHaveCount(0);
});

for (const role of ['editor', 'viewer']) {
  test('@F40 скрывает управление от ' + role + ' даже по прямой ссылке', async ({ page }) => {
    await session(page, role);
    const requests: string[] = [];
    await page.route(/\/api\/v1\/groups(\/|$)/, (r) => {
      requests.push(r.request().url());
      return r.abort();
    });
    await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    for (const url of ['/groups', '/groups/new', path]) {
      await page.goto(url);
      await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
      await expect(page.getByRole('link', { name: 'Группы доступа' })).toHaveCount(0);
    }
    expect(requests).toEqual([]);
  });
}

test('@G07 № 019 @F40 ошибка чтения, повтор, поиск и возврат к строке без построчных запросов', async ({
  page,
}) => {
  await session(page, 'admin');
  let details = 0;
  let pending: Route | undefined;
  const items = [group, { ...group, id: id.slice(0, -1) + '4', name: 'Юг' }];
  await page.route(api, (r) => r.fulfill({ json: { items } }));
  await page.route(
    api,
    (r) => {
      pending = r;
    },
    { times: 1 },
  );
  await page.route(api + '/*', (r) => {
    details++;
    return r.fulfill({ headers, json: group });
  });
  await page.goto('/groups');
  await expect(page.getByText('Загружаем группы…')).toBeVisible();
  await expect.poll(() => !!pending).toBe(true);
  await pending!.fulfill({ status: 500, json: { error: 'internal_error' } });
  await expect(page.getByRole('alert')).toContainText('Не удалось получить ответ');
  await page.getByRole('button', { name: 'Обновить' }).click();
  const row = page.getByRole('link', { name: 'Север', exact: true });
  await expect(row).toBeVisible();
  expect(details).toBe(0);
  const search = page.getByLabel(/Поиск/);
  await search.fill('Запад');
  await expect(page.getByText(/ничего не найдено/i)).toBeVisible();
  await search.fill('сев');
  await row.press('Enter');
  await expect(page.getByLabel('Имя группы')).toHaveValue(group.name);
  await page.goBack();
  await expect(row).toBeFocused();
  await expect(search).toHaveValue('сев');
  const south = page.getByRole('link', { name: 'Юг', exact: true });
  await expect(south).toHaveCount(0);
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(south).toBeVisible();
  await expect(search).toHaveValue('');
});

test('@F40 имя из 128 символов Unicode, дубль и сверка создания после потери ответа', async ({
  page,
}) => {
  await session(page, 'admin');
  const name = '🌍'.repeat(128);
  let writes = 0;
  let checked = false;
  await page.route(api, (r) => {
    if (r.request().method() === 'GET') {
      checked = writes === 2;
      return r.fulfill({ json: { items: checked ? [{ ...group, name: 'Я' }] : [] } });
    }
    if (++writes === 1) {
      expect(r.request().postDataJSON()).toEqual({ name });
      return r.fulfill({ status: 409, json: { error: 'name_taken' } });
    }
    expect(r.request().postDataJSON()).toEqual({ name: 'Я' });
    return r.abort();
  });
  await page.goto('/groups/new');
  const field = page.getByLabel('Имя группы');
  const submit = page.getByRole('button', { name: 'Создать группу' });
  for (const invalid of ['   ', name + 'Я']) {
    await field.fill(invalid);
    await field.press('Enter');
    await expect(field).toHaveValue(invalid);
    await expect(field).toHaveAttribute('aria-invalid', 'true');
  }
  expect(writes).toBe(0);
  await field.fill(' ' + name + ' ');
  await submit.click();
  await expect(field).toHaveAttribute('aria-invalid', 'true');
  await expect(field).toHaveValue(' ' + name + ' ');
  await expect(page.getByText('Группа с таким именем уже существует.')).toBeVisible();
  await field.fill('Я');
  await submit.click();
  await expect.poll(() => checked).toBe(true);
  await expect(page.getByRole('link', { name: 'Открыть группу' })).toHaveAttribute('href', path);
  expect(writes).toBe(2);
});

for (const status of [409, 428]) {
  test('@F40 ручной перенос после ' + status + ' использует свежий ETag', async ({ page }) => {
    await session(page, 'admin');
    let writes = 0;
    await page.route(api + '/' + id, (r) => {
      if (r.request().method() === 'GET')
        return r.fulfill(
          writes
            ? { headers: { ETag: '"v2"' }, json: { ...group, name: 'Запад', revision: 2 } }
            : { headers, json: group },
        );
      expect(r.request().postDataJSON()).toEqual({ name: 'Восток' });
      if (++writes === 1)
        return r.fulfill({
          status,
          json: { error: status === 409 ? 'version_conflict' : 'if_match_required' },
        });
      expect(r.request().headers()['if-match']).toBe('"v2"');
      return r.fulfill({
        status: 422,
        json: { error: 'validation_failed', fields: [{ path: '/name', code: 'invalid_name' }] },
      });
    });
    await page.goto(path);
    const field = page.getByLabel('Имя группы');
    await field.fill('Восток');
    const save = page.getByRole('button', { name: 'Сохранить', exact: true });
    await save.click();
    if (status === 409) {
      for (const value of ['Север', 'Запад', 'Восток'])
        await expect(page.getByRole('main')).toContainText(value);
    }
    await page.getByRole('button', { name: 'Перенести изменения' }).click();
    expect(writes).toBe(1);
    await expect(field).toHaveValue('Восток');
    await save.click();
    await expect(field).toHaveAttribute('aria-invalid', 'true');
    await expect(field).toHaveValue('Восток');
    expect(writes).toBe(2);
  });
}

test('@F40 отказ удаления показывает зависимость без каскадных запросов', async ({ page }) => {
  await session(page, 'admin');
  const writes: string[] = [];
  page.on('request', (req) => {
    if (req.method() !== 'GET') writes.push(req.method() + ' ' + new URL(req.url()).pathname);
  });
  await page.route(api + '/' + id, (r) =>
    r.request().method() === 'GET'
      ? r.fulfill({ headers, json: group })
      : r.fulfill({
          status: 409,
          json: {
            error: 'resource_in_use',
            dependencies: [{ type: 'report', id }],
            truncated: true,
          },
        }),
  );
  await page.goto(path);
  await confirmDelete(page);
  await expect(page.getByRole('link', { name: 'Отчёт ' + id })).toHaveAttribute(
    'href',
    '/reports/' + id + '/edit',
  );
  await expect(page).toHaveURL(path);
  expect(writes).toEqual(['DELETE /api/v1' + path]);
});

test('@F40 после понижения роли поздний ответ списка не возвращает закрытые данные', async ({
  page,
}) => {
  await session(page, 'admin');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(api, (r) => r.fulfill({ json: { items: [group] } }));
  await page.goto('/groups');
  await expect(page.getByRole('link', { name: group.name })).toBeVisible();
  let pending: Route | undefined;
  await page.route(api, (r) => {
    pending = r;
  });
  await page.getByRole('button', { name: 'Обновить' }).click();
  await expect(page.getByText(/Обновляем…/)).toBeVisible();
  await expect.poll(() => !!pending).toBe(true);
  await session(page, 'viewer');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await pending!.fulfill({ json: { items: [{ ...group, name: 'Закрытая группа' }] } });
  await expect(page.getByText(/Север|Закрытая группа|Группы доступа/)).toHaveCount(0);
});

for (const outcome of ['обрыв', '404']) {
  test('@F40 сверяет группу по ID без повтора DELETE — ' + outcome, async ({ page }) => {
    await session(page, 'admin');
    const methods: string[] = [];
    await page.route(api + '/' + id, (r) => {
      methods.push(r.request().method());
      if (r.request().method() === 'DELETE' && outcome === 'обрыв') return r.abort();
      return methods.includes('DELETE')
        ? r.fulfill({ status: 404, json: { error: 'not_found' } })
        : r.fulfill({ headers, json: group });
    });
    await page.goto(path);
    await confirmDelete(page);
    await expect(page.getByText(/Объект недоступен/)).toBeVisible();
    await expect(page.getByText(/Группа удалена/)).toHaveCount(0);
    await expect(page.getByRole('heading', { name: group.name })).toHaveCount(0);
    await expect(page.getByLabel('Имя группы')).toHaveCount(0);
    expect(methods.slice(0, 3)).toEqual(['GET', 'DELETE', 'GET']);
    expect(methods.filter((method) => method === 'DELETE')).toHaveLength(1);
  });
}

test('@F40 удаление последней строки второй страницы возвращает на первую с фокусом в поиске', async ({
  page,
}) => {
  await session(page, 'admin');
  const items = Array.from({ length: 50 }, (_, i) => ({
    ...group,
    id: id.slice(0, -3) + (100 + i),
    name: 'Группа ' + (100 + i),
  }));
  items.push(group);
  await page.route(api, (r) => r.fulfill({ json: { items } }));
  await page.route(api + '/' + id, (r) => {
    if (r.request().method() === 'GET') return r.fulfill({ headers, json: group });
    expect(r.request().method()).toBe('DELETE');
    items.pop();
    return r.fulfill({ status: 204 });
  });
  await page.goto('/groups');
  await page.getByRole('button', { name: 'Далее' }).click();
  await page.getByRole('link', { name: group.name }).click();
  await confirmDelete(page);
  await expect(page.getByRole('link', { name: 'Группа 100' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Далее' })).toHaveCount(0);
  await expect(page.getByRole('searchbox')).toBeFocused();
});

test('@F40 возврат фокуса во время GET после сохранения не оставляет прежнюю ревизию', async ({
  page,
}) => {
  await session(page, 'admin');
  const updated = { ...group, name: 'Запад', revision: 2 };
  let writes = 0;
  let interrupted = false;
  await page.route(api + '/' + id, async (r) => {
    if (r.request().method() === 'PUT') {
      writes++;
      expect(r.request().postDataJSON()).toEqual({ name: updated.name });
    } else if (!writes) return r.fulfill({ headers, json: group });
    else if (!interrupted) {
      interrupted = true;
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      return r.abort();
    }
    return r.fulfill({ headers: { ETag: '"v2"' }, json: updated });
  });
  await page.goto(path);
  const input = page.getByLabel('Имя группы');
  await input.fill(updated.name);
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText('Изменения сохранены.')).toBeVisible();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(input).toHaveValue(updated.name);
  await expect(input).toBeEnabled();
  expect(interrupted).toBe(true);
  expect(writes).toBe(1);
});

test('@R08 создание и прямой адрес сохраняют описание без строки ID', async ({ page }) => {
  await session(page, 'admin');
  const description = 'Отчёты отдела\nВторая строка';
  await page.route(api, (route) => {
    expect(route.request().postDataJSON()).toEqual({ name: group.name, description });
    return route.fulfill({ status: 201, json: { ...group, description } });
  });
  await page.route(api + '/' + id, (route) =>
    route.fulfill({ headers, json: { ...group, description } }),
  );
  await page.goto('/groups/new');
  const name = page.getByLabel('Имя группы');
  await name.fill(group.name);
  await name.press('Tab');
  const field = page.getByLabel('Описание');
  await expect(field).toBeFocused();
  await field.fill(description);
  await page.getByRole('button', { name: 'Создать группу' }).click();
  await expect(page).toHaveURL(path);
  async function checkCard() {
    await expect(name).toHaveValue(group.name);
    await expect(field).toHaveValue(description);
    await expect(page.locator('time')).toHaveAttribute('datetime', group.created_at);
    await expect(page.locator('time')).toHaveText(/GMT|UTC/);
    await expect(page.getByText('ID', { exact: true })).toHaveCount(0);
    await expect(page.getByRole('main')).not.toContainText(id);
  }
  await checkCard();
  await page.reload();
  await checkCard();
});

test('@R08 правка одного описания переносится на новую ревизию без отмены переименования', async ({
  page,
}) => {
  await session(page, 'admin');
  let current = { ...group, description: '' };
  let writes = 0;
  await page.route(api + '/' + id, (route) => {
    const request = route.request();
    if (request.method() === 'PUT') {
      expect(request.headers()['if-match']).toBe('"v' + current.revision + '"');
      expect(request.postDataJSON()).toEqual({ name: current.name, description: 'Мой текст' });
      if (++writes === 1) {
        current = { ...group, name: 'Запад', description: 'Другой текст', revision: 2 };
        return route.fulfill({ status: 409, json: { error: 'version_conflict' } });
      }
      current = { ...current, description: 'Мой текст', revision: 3 };
    }
    return route.fulfill({ headers: { ETag: '"v' + current.revision + '"' }, json: current });
  });
  await page.goto(path);
  const field = page.getByLabel('Описание');
  const save = page.getByRole('button', { name: 'Сохранить', exact: true });
  await expect(page.getByLabel('Имя группы')).toHaveValue(group.name);
  await expect(page.getByRole('main')).not.toContainText(id);
  await expect(field).toHaveValue('');
  await field.fill('Мой текст');
  await save.click();
  await expect(page.getByText('Другой текст', { exact: true })).toBeVisible();
  await expect(field).toHaveValue('Мой текст');
  await expect(save).toBeDisabled();
  await page.getByRole('button', { name: 'Перенести изменения' }).click();
  expect(writes).toBe(1);
  await expect(page.getByLabel('Имя группы')).toHaveValue('Запад');
  await expect(field).toHaveValue('Мой текст');
  await save.click();
  await expect(page.getByText('Ревизия 3')).toBeVisible();
  await page.reload();
  await expect(field).toHaveValue('Мой текст');
  expect(writes).toBe(2);
});

test('@R09 состав, выбор на разных страницах и добавление с актуальной ревизией', async ({
  page,
}) => {
  await session(page, 'admin');
  const other = { id: id.slice(0, -1) + '9', name: 'Юг' };
  const users = ['ivan', 'pavel', 'olga'].map((login, index) => ({
    id: id.slice(0, -1) + (index + 3),
    login,
    display_name: ['Иван', 'Павел', 'Ольга'][index],
    email: login + '@example.com',
    source: index === 2 ? 'ldap' : 'local',
    role: 'editor',
    permissions: ['publish_reports'],
    disabled: false,
    groups: index === 2 ? [group] : [other],
  }));
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: group }));
  await page.route('**/api/v1/users?*', (r) => {
    const offset = Number(new URL(r.request().url()).searchParams.get('offset'));
    return r.fulfill({ json: { items: users.slice(offset, offset + 1), total: users.length } });
  });
  const writes: string[] = [];
  await page.route('**/api/v1/users/*', (r) => {
    const req = r.request();
    const u = users.find((user) => req.url().endsWith('/' + user.id))!;
    const etag = '"' + u.login + '"';
    if (req.method() === 'PUT') {
      expect(req.headers()['if-match']).toBe(etag);
      expect(req.postDataJSON()).toEqual({
        display_name: u.display_name,
        email: u.email,
        role: u.role,
        permissions: u.permissions,
        disabled: false,
        groups: [other.id, id],
      });
      writes.push(u.login);
      u.groups.push(group);
    }
    return r.fulfill({ headers: { ETag: etag }, json: u });
  });
  await page.goto(path);
  const search = page.getByLabel('Имя или логин');
  await expect(page.getByText('Ольга (olga)')).toBeVisible();
  await page.getByLabel('Описание').fill('Черновик');
  await search.fill('ИВА');
  await page.getByLabel('Иван (ivan)').check();
  await search.fill('pav');
  await page.getByLabel('Павел (pavel)').check();
  await page.getByRole('button', { name: /Добавить выбранных/ }).click();
  await expect(page.getByText('Иван (ivan)')).toBeVisible();
  await expect(page.getByText('Павел (pavel)')).toBeVisible();
  await expect(page.getByLabel('Описание')).toHaveValue('Черновик');
  await search.clear();
  await expect(page.getByRole('checkbox')).toHaveCount(0);
  expect(writes).toEqual(['ivan', 'pavel']);
});

test('@R09 частичный результат, конфликт, повтор и потеря ответа', async ({ page }) => {
  const users = ['anna', 'boris', 'vera', 'ivan', 'oleg'].map((login, index) => ({
    id: id.slice(0, -1) + (index + 2),
    login,
    display_name: login,
    email: '',
    source: 'local',
    role: index === 0 ? 'admin' : 'viewer',
    permissions: [],
    groups: [] as (typeof group)[],
    disabled: false,
  }));
  let checks = 0;
  await page.route('**/api/v1/auth/me', (r) => {
    checks++;
    const me = users[0]!;
    return r.fulfill({
      json: {
        ...me,
        groups: me.groups.map((g) => g.name),
        group_details: me.groups,
        csrf_token: 'csrf',
        must_change_password: false,
        telegram_linked: false,
        report_timezone: 'Europe/Moscow',
      },
    });
  });
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: group }));
  await page.route('**/api/v1/users?*', (r) =>
    r.fulfill({ json: { items: users, total: users.length } }),
  );
  await page.route('**/api/v1/users?*', (r) => r.fulfill({ status: 500, json: {} }), { times: 1 });
  const writes: string[] = [];
  await page.route('**/api/v1/users/*', (r) => {
    const u = users.find((user) =>
      r
        .request()
        .url()
        .endsWith('/' + user.id),
    )!;
    if (u.login === 'boris') return r.fulfill({ status: 404, json: { error: 'not_found' } });
    if (u.login === 'vera') u.groups = [group];
    if (r.request().method() === 'PUT') {
      writes.push(u.login);
      if (u.login === 'ivan' && u.role === 'viewer') {
        u.role = 'editor';
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      }
      u.groups = [group];
      if (u.login === 'oleg') return r.abort();
    }
    return r.fulfill({ json: u, headers: { ETag: '"account"' } });
  });
  await page.goto(path);
  await expect(page.getByRole('alert')).toContainText('Не удалось получить ответ');
  await page.getByLabel('Описание').fill('Новая сводка');
  await page.getByText('Обновить состав').click();
  await expect(page.getByRole('checkbox')).toHaveCount(5);
  for (const box of await page.getByRole('checkbox').all()) await box.check();
  await page.getByText(/Добавить выбранных/).click();
  for (const text of [
    'anna — Добавлен',
    'boris — Объект недоступен',
    'vera — Уже в группе',
    'ivan — Конфликт версий',
    'oleg — Уже в группе',
  ])
    await expect(page.getByText(text)).toBeVisible();
  await expect(page.getByText(/Было «viewer».*«editor»/)).toBeVisible();
  await expect.poll(() => checks).toBeGreaterThan(1);
  await expect(page.getByText('Добавить выбранных (0)')).toBeVisible();
  await expect(page.getByLabel('Описание')).toHaveValue('Новая сводка');
  expect(writes).toEqual(['anna', 'ivan', 'oleg']);
  await page.getByLabel('ivan (ivan)').check();
  await page.getByText('Добавить выбранных (1)').press('Enter');
  await expect(page.getByText('ivan — Добавлен в группу.')).toBeVisible();
  expect(writes).toEqual(['anna', 'ivan', 'oleg', 'ivan']);
});

test('@R09 отзыв доступа останавливает добавление', async ({ page }) => {
  await session(page, 'admin');
  const users = ['anna', 'boris'].map((login, index) => ({
    id: id.slice(0, -1) + (index + 3),
    login,
    display_name: login,
    source: 'local',
    role: 'viewer',
    groups: [],
  }));
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: group }));
  await page.route('**/api/v1/users?*', (r) => r.fulfill({ json: { items: users, total: 2 } }));
  const reads: string[] = [];
  await page.route('**/api/v1/users/*', async (r) => {
    reads.push(r.request().url());
    await session(page, 'viewer');
    await r.fulfill({ status: 403, json: { error: 'forbidden' } });
  });
  await page.goto(path);
  await page.getByLabel('anna (anna)').check();
  await page.getByLabel('boris (boris)').check();
  await page.getByText(/Добавить выбранных/).click();
  await expect(page.getByText('Имя или логин')).toBeHidden();
  await expect(page.getByText('boris (boris)')).toBeHidden();
  expect(reads).toHaveLength(1);
});

test('@G05 № 009 закладка, создание и возврат к группе на второй странице', async ({ page }) => {
  await session(page, 'admin');
  const items = Array.from({ length: 90 }, (_, i) => ({
    ...group,
    id: id.slice(0, -3) + (100 + i),
    name: 'Север ' + (100 + i),
  }));
  items.push(group);
  await page.route(api, (r) => r.fulfill({ json: { items } }));
  await page.route(api + '/' + id, (r) => r.fulfill({ headers, json: group }));
  await page.goto('/groups/new');
  const back = page.getByRole('button', { name: 'Группы доступа', exact: true });
  const title = page.getByRole('heading', { name: 'Новая группа доступа' });
  await expect(title).toBeVisible();
  expect((await title.boundingBox())!.x).toBe((await back.boundingBox())!.x);
  await back.click();
  await expect(page).toHaveURL('/groups');
  const search = page.getByRole('searchbox');
  await search.fill('сев');
  await page.getByRole('button', { name: 'Далее' }).click();
  const create = page.getByRole('link', { name: 'Создать группу' });
  await create.click();
  await back.click();
  await expect(create).toBeFocused();
  const row = page.getByRole('link', { name: 'Север', exact: true });
  await row.scrollIntoViewIfNeeded();
  const y = await page.evaluate(() => window.scrollY);
  expect(y).toBeGreaterThan(0);
  await row.click();
  await expect(page.getByLabel('Имя группы')).toHaveValue(group.name);
  await back.click();
  await expect(row).toBeFocused();
  await expect(search).toHaveValue('сев');
  await expect(page.getByRole('button', { name: 'Далее' })).toBeDisabled();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(y);
});
