import { ownerRights, readerRights } from './report-rights';
import { colors, expectIndicator } from './indicator';
import { avatar } from './account-menu';
import { expect, test, type Page, type Route } from '@playwright/test';
import type { Me } from '../src/shared/api';
import { id, session } from './lua-fixture';

const me: Me = {
  id,
  login: 'anna',
  display_name: 'Анна',
  email: '',
  source: 'local',
  role: 'editor',
  permissions: [],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};

const roles: [Me['role'], Me['permissions']][] = [
  ['viewer', []],
  ['editor', []],
  ['editor', ['manage_delivery']],
  ['editor', ['publish_reports']],
  ['editor', ['manage_delivery', 'publish_reports']],
  ['admin', []],
];

for (const role of ['viewer', 'editor', 'admin']) {
  test('@C09 @R04 просмотр и рассылка без дополнительных прав · ' + role, async ({ page }) => {
    await session(page, role);
    const viewer = role === 'viewer';
    const report = {
      ...readerRights,
      name: 'sla',
      title: 'Контроль',
      active: true,
      uses_period: false,
    };
    const full = {
      active: true,
      archived: false,
      groups: [],
      ...ownerRights,
      all: true,
      updated_at: '2026-12-01T10:00:00Z',
    };
    const row = viewer
      ? { id, ...report }
      : { id, name: report.name, title: report.title, ...full };
    const requests: string[] = [];
    await page.route('**/api/v1/**', (route) => {
      const path = new URL(route.request().url()).pathname.slice('/api/v1'.length);
      if (path === '/auth/me') return route.fallback();
      requests.push(route.request().method() + ' ' + path);
      if (path === '/reports') return route.fulfill({ json: { items: [row], total: 1 } });
      if (path === '/reports/' + id + '/outputs/out/view')
        return route.fulfill({ json: { status: 'unavailable' } });
      if (path === '/reports/' + id) {
        const output = { title: 'Итоги', formats: ['html'] };
        return route.fulfill({
          json: viewer
            ? {
                id,
                revision: 1,
                ...report,
                outputs: [{ node_id: 'out', ...output, dashboard: true }],
              }
            : {
                id,
                revision: 1,
                active: true,
                archived: false,
                ...ownerRights,
                dsl: {
                  ...report,
                  active: true,
                  nodes: [{ id: 'out', component: 'snk.report', properties: output }],
                },
              },
        });
      }
      return route.fulfill({ json: [] });
    });
    await page.goto('/reports');
    const list = page.getByLabel('Список отчётов');
    await expectIndicator(list, 'Активен', 'circle-check', colors.dark.good);
    await expect(list.getByRole('link', { name: 'Запуски' })).toHaveCount(0);
    const columns = viewer
      ? ['Отчёт', 'Состояние', 'Период']
      : ['Отчёт', 'Состояние', 'Последний запуск', 'Управление'];
    await expect(list.getByRole('columnheader')).toHaveText(columns);
    await expect(list.getByRole('cell')).toHaveCount(columns.length);
    const edit = list.getByRole('link', { name: 'Редактировать' });
    const actions = list.getByRole('button', { name: 'Действия' });
    if (viewer) {
      await expect(edit).toHaveCount(0);
      await expect(actions).toHaveCount(0);
    } else {
      await expect(edit).toHaveAccessibleName('Редактировать sla');
      await expect(edit.locator('svg.lucide-pencil')).toBeVisible();
      await list.getByRole('link', { name: /Контроль/ }).press('Tab');
      await expect(edit).toBeFocused();
      await expect(edit).toHaveCSS('outline-width', '2px');
      await expect(edit).toHaveAttribute('href', '/reports/' + id + '/edit');
      await actions.click();
      await expect(page.getByRole('menuitem', { name: 'Запустить с рассылкой' })).toBeVisible();
      await page.keyboard.press('Escape');
    }
    await list.getByRole('link', { name: /Контроль/ }).click();
    await expect(page).toHaveURL('/reports/' + id);
    await expect(page.getByRole('navigation', { name: 'Выходы отчёта' })).toHaveCount(0);
    await expect
      .poll(() => [...requests].sort())
      .toEqual([
        'GET /reports',
        'GET /reports/' + id,
        'POST /home/visits',
        'POST /reports/' + id + '/outputs/out/view',
      ]);
  });
}

for (const [role, permissions] of roles) {
  test(`@F43 @R02 @R03 @G05 № 065 меню и прямые ссылки · ${[role, ...permissions].join(' ')}`, async ({
    page,
  }) => {
    const admin = role === 'admin';
    const edit = role !== 'viewer';
    const delivery = admin || permissions.includes('manage_delivery');
    const publish = admin || permissions.includes('publish_reports');
    const requests: string[] = [];
    await page.route('**/api/v1/**', (route) => {
      const path = new URL(route.request().url()).pathname.slice('/api/v1'.length);
      if (path === '/auth/me')
        return route.fulfill({
          json: { ...me, role, permissions },
        });
      if (path === '/reports') return route.fulfill({ json: { items: [], total: 0 } });
      requests.push(path);
      if (path === '/reports/' + id)
        return route.fulfill({
          headers: { ETag: '"v1"' },
          json: {
            id,
            revision: 1,
            version: 1,
            active: true,
            archived: false,
            access: { all: false, groups: [] },
            ...ownerRights,
            dsl: { schema_version: 2, name: 'sla', title: 'SLA', active: true, nodes: [] },
          },
        });
      return route.fulfill({ json: { items: [], total: 0 } });
    });
    const empty = page.getByText('Нет доступных отчётов.');
    await page.goto('/reports');
    await expect(empty).toBeVisible();
    const menu = page.getByRole('navigation', { name: 'Навигация кабинета' });
    await expect(menu.getByText('Библиотека элементов')).toHaveCount(edit ? 1 : 0);
    await expect(menu.getByRole('heading')).toHaveText(
      edit ? ['Работа', 'Ресурсы', 'Доставка'] : ['Работа'],
    );
    await expect(menu.getByRole('link')).toHaveText([
      'Главная',
      'Отчёты',
      'Дашборды',
      'Наборы данных',
      'Исследование',
      'Запуски',
      ...(edit ? ['Подключения'] : []),
      ...(edit ? ['Получатели', 'Чаты', 'Расписания', 'Оповещения'] : []),
    ]);
    await expect(menu.getByRole('button', { name: 'Выйти' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /^Тема / })).toHaveCount(0);
    await avatar(page).click();
    await expect(page.getByText('Администрирование', { exact: true })).toHaveCount(admin ? 1 : 0);
    for (const [label, path] of [
      ['Профиль', '/profile'],
      ['Пароль', '/password'],
    ] as const) {
      await expect(page.getByRole('link', { name: label, exact: true })).toHaveAttribute(
        'href',
        path,
      );
    }
    for (const [label, path] of [
      ['Учётные записи', '/users'],
      ['Группы доступа', '/groups'],
      ['Сопоставления AD', '/ldap-mappings'],
      ['Подключения', '/connections'],
      ['Настройки интеграций', '/integrations'],
      ['Аудит', '/audit'],
      ['Состояние системы', '/system'],
    ] as const) {
      const link = page.getByRole('banner').getByRole('link', { name: label, exact: true });
      if (admin) await expect(link).toHaveAttribute('href', path);
      else await expect(link).toHaveCount(0);
    }
    await page.getByRole('button', { name: 'Тема Тёмная' }).click();
    for (const name of ['Тёмная', 'Светлая', 'Системная']) {
      await expect(page.getByRole('button', { name, exact: true })).toHaveAttribute(
        'aria-pressed',
        String(name === 'Тёмная'),
      );
    }
    await expect(page.getByRole('button', { name: 'Выйти', exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('link', { name: 'Создать отчёт' })).toHaveCount(edit ? 1 : 0);

    if (!edit) {
      for (const path of ['/connections', '/connections/new', '/connections/' + id]) {
        await page.goto(path);
        await expect(page).toHaveURL('/reports');
        await expect(empty).toBeVisible();
        await expect(page.getByRole('alert')).toContainText(
          'Подключения доступны редакторам и администраторам.',
        );
      }
      expect(requests).toEqual([]);
    }

    await page.goto('/recipients/new');
    if (delivery)
      await expect(page.getByRole('button', { name: 'Создать получателя' })).toBeVisible();
    else {
      await expect(empty).toBeVisible();
      expect(requests).toEqual([]);
    }

    await page.goto('/reports/' + id + '/links');
    if (!edit) {
      await expect(empty).toBeVisible();
      expect(requests).toEqual([]);
      return;
    }
    await expect(page.getByText('Публичных ссылок пока нет.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Создать ссылку' })).toHaveCount(publish ? 1 : 0);
    if (!publish) await expect(page.getByText(/нужно право публикации/)).toBeVisible();
  });
}

test('@F43 конфликт двух вкладок, ручной перенос и отказ 413 сохраняют ввод', async ({
  context,
  page,
}) => {
  const other = await context.newPage();
  const group = { id, name: 'Север', revision: 1, created_at: '2026-01-01T10:00:00Z' };
  const writes: string[] = [];
  await context.route('**/api/v1/users?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await context.route('**/api/v1/groups/' + id + '/removal-impact', (r) =>
    r.fulfill({
      headers: { ETag: '"impact"' },
      json: { name: group.name, member_count: 0, assignments: [], blocked: false },
    }),
  );
  await context.route('**/api/v1/groups/' + id, (route) => {
    const request = route.request();
    const etag = '"v' + group.revision + '"';
    if (request.method() === 'GET') return route.fulfill({ headers: { ETag: etag }, json: group });
    const version = request.headers()['if-match']!;
    writes.push(version);
    if (version !== etag)
      return route.fulfill({ status: 409, json: { error: 'version_conflict' } });
    if (writes.length === 3)
      return route.fulfill({ status: 413, json: { error: 'body_too_large' } });
    group.name = request.postDataJSON().name;
    group.revision++;
    return route.fulfill({ json: group });
  });
  const save = (tab: Page) => tab.getByRole('button', { name: 'Сохранить', exact: true });
  for (const tab of [page, other]) {
    await session(tab, 'admin');
    await tab.goto('/groups/' + id);
    await expect(tab.getByLabel('Имя группы')).toHaveValue('Север');
  }
  const input = other.getByLabel('Имя группы');
  await input.fill('Восток');
  await page.getByLabel('Имя группы').fill('Запад');
  await save(page).click();
  await expect(page.getByText('Изменения сохранены.')).toBeVisible();
  await save(other).click();
  await expect(other.getByRole('main')).toContainText('Запад');
  await other.getByRole('button', { name: 'Перенести изменения' }).click();
  expect(writes).toEqual(['"v1"', '"v1"']);
  await save(other).click();
  await expect(other.getByRole('alert')).toContainText('Размер запроса');
  await expect(input).toHaveValue('Восток');
  expect(group.name).toBe('Запад');
  expect(writes).toEqual(['"v1"', '"v1"', '"v2"']);
  await save(other).click();
  await expect(other.getByText('Изменения сохранены.')).toBeVisible();
  await other.reload();
  await expect(input).toHaveValue('Восток');
  expect(writes).toHaveLength(4);
});

test('@F43 понижение роли и снятие группы в другой вкладке закрывают открытый дашборд', async ({
  context,
  page,
}) => {
  const admin = await context.newPage();
  const group = { id, name: 'Север' };
  const user = {
    id: id.slice(0, -1) + '3',
    login: 'boris',
    display_name: 'Борис',
    email: '',
    source: 'local',
    role: 'editor',
    permissions: [],
    groups: [group],
    disabled: false,
    locked: false,
    telegram_linked: false,
    last_login_at: null,
    created_at: '2026-01-01T10:00:00Z',
    revision: 1,
  };
  await session(admin, 'admin');
  await admin.route('**/api/v1/groups', (r) => r.fulfill({ json: { items: [group] } }));
  await admin.route('**/api/v1/users/*/tokens', (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  await admin.route('**/api/v1/users/' + user.id, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().postDataJSON()).toMatchObject({ role: 'viewer', groups: [] });
      user.role = 'viewer';
      user.groups = [];
      user.revision++;
    }
    return r.fulfill({ headers: { ETag: '"v' + user.revision + '"' }, json: user });
  });
  const profile = () => ({ ...me, ...user, groups: user.groups.map((g) => g.name) });
  let signedIn = false;
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill(signedIn ? { json: profile() } : { status: 401, json: { error: 'unauthorized' } }),
  );
  await page.route('**/api/v1/auth/login', (r) => {
    signedIn = true;
    return r.fulfill({ json: profile() });
  });
  const title = 'Закрытый SLA';
  const dsl = {
    name: 'sla',
    title,
    active: true,
    uses_period: false,
    nodes: [{ id: 'out', component: 'snk.report', properties: { formats: ['html'] } }],
  };
  await page.route('**/api/v1/reports/*', (r) =>
    r.fulfill(
      user.role === 'editor'
        ? { json: { id, active: true, archived: false, ...ownerRights, revision: 1, dsl } }
        : {
            status: 404,
            json: {
              error: 'not_found',
              message: r.request().url().endsWith(id) ? title : 'Неизвестный отчёт',
            },
          },
    ),
  );
  const dashboard = '/reports/' + id + '/dashboards/out';
  const view = '/api/v1/reports/' + id + '/outputs/out/view';
  await page.route('**' + view, (r) =>
    r.fulfill({
      json: {
        status: 'ready',
        revision: 1,
        generated_at: user.created_at,
        cached: false,
        result_url: view + '/' + id,
      },
    }),
  );
  await page.route('**' + view + '/' + id, (r) =>
    r.fulfill({ contentType: 'text/html; charset=utf-8', body: '<p>Результат SLA</p>' }),
  );
  await page.goto(dashboard);
  await page.getByLabel('Логин', { exact: true }).fill(user.login);
  await page.getByLabel('Пароль', { exact: true }).fill('test-only');
  await page.getByRole('button', { name: 'Войти', exact: true }).click();
  await expect(page).toHaveURL(dashboard);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Результат SLA');

  await admin.goto('/users/' + user.id);
  await admin.getByLabel(/^Роль/).selectOption('viewer');
  await admin.getByLabel(group.name).uncheck();
  await admin.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(admin.getByText('Ревизия 2')).toBeVisible();
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  const unavailable = page.getByText('Объект недоступен.');
  await expect(unavailable).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page.getByText(title)).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Доступ', exact: true })).toHaveCount(0);
  const closed = await page.getByRole('main').innerText();
  await page.goto('/reports/' + user.id + '/dashboards/out');
  await expect(unavailable).toBeVisible();
  expect(await page.getByRole('main').innerText()).toBe(closed);
});

test('@F43 медленный поиск не подменяет свежую выдачу', async ({ page }) => {
  await session(page, 'viewer');
  // Доставляем ответ даже при отмене чтения, как при гонке с уже полученным ответом.
  await page.addInitScript(() => {
    const fetch = window.fetch.bind(window);
    window.fetch = (input, init) => {
      const url = new URL(input instanceof Request ? input.url : input, location.href);
      return fetch(input, url.searchParams.get('q') === 'Север' ? { ...init, signal: null } : init);
    };
  });
  let delayed: Route | undefined;
  const row = (title: string) => ({
    items: [{ ...readerRights, id, name: 'sla', title, active: true, uses_period: false }],
    total: 1,
  });
  await page.route('**/api/v1/reports?*', (route) => {
    const term = new URL(route.request().url()).searchParams.get('q');
    if (term === 'Север') delayed = route;
    else return route.fulfill({ json: row(term || 'Все') });
  });
  await page.goto('/reports');
  const search = page.getByRole('searchbox');
  await search.fill('Север');
  await expect.poll(() => !!delayed).toBe(true);
  await search.fill('Юг');
  const fresh = page.getByRole('link', { name: 'Юг' });
  await expect(fresh).toBeVisible();
  const finished = page.waitForEvent(
    'requestfinished',
    (request) => request === delayed!.request(),
  );
  await delayed!.fulfill({ json: row('Север') });
  await finished;
  await page.evaluate(
    () =>
      new Promise<void>((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
      ),
  );
  await expect(fresh).toBeVisible();
  await expect(page.getByRole('link', { name: 'Север' })).toHaveCount(0);
});

for (const role of ['admin', 'editor', 'viewer'] as const) {
  test('@R11 доступные группы вне страницы отчётов · ' + role, async ({ page }) => {
    const own = { id, name: 'Север', description: '' };
    const other = { id: '00000000-0000-0000-0000-000000000002', name: 'Южный' };
    let reads = 0;
    await page.route('**/api/v1/auth/me', (r) =>
      r.fulfill({ json: { ...me, role, groups: [own.name], group_details: [own] } }),
    );
    await page.route('**/api/v1/groups', (r) => {
      reads++;
      return r.fulfill({ json: { items: [own, other] } });
    });
    await page.route('**/api/v1/reports**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    await page.goto('/reports');
    const field = page.getByLabel('Группы', { exact: true });
    await field.click();
    await expect(page.getByRole('option', { name: own.name })).toBeVisible();
    const foreign = page.getByRole('option', { name: other.name });
    await expect(foreign).toHaveCount(role === 'viewer' ? 0 : 1);
    await field.fill(other.name);
    await expect(foreign).toHaveCount(role === 'viewer' ? 0 : 1);
    expect(reads).toBe(role === 'viewer' ? 0 : 1);
  });
}

test('@R11 поздний справочник редактора после потери прав', async ({ page }) => {
  let role = 'editor';
  const own = { id, name: 'Север', description: '' };
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, role, groups: [own.name], group_details: [own] } }),
  );
  await page.route('**/api/v1/reports**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/groups', async (r) => {
    await wait;
    await r.fulfill({ json: { items: [{ id, name: 'Недоступная' }] } });
  });
  await page.goto('/reports');
  const field = page.getByLabel('Группы', { exact: true });
  const pending = page.waitForRequest('**/api/v1/groups');
  await field.click();
  await pending;
  role = 'viewer';
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByLabel('Активность')).toHaveCount(0);
  release();
  await field.click();
  await expect(page.getByRole('option', { name: own.name })).toBeVisible();
  await expect(page.getByText('Недоступная')).toHaveCount(0);
});

for (const [role, permissions] of roles) {
  if (role !== 'editor') continue;
  test(
    '@G12 один получатель · ' + (permissions.join(' ') || 'без полномочий'),
    async ({ page }) => {
      const allowed = permissions.includes('manage_delivery');
      await page.route('**/api/v1/auth/me', (r) =>
        r.fulfill({ json: { ...me, role, permissions } }),
      );
      const record = {
        id,
        name: 'Контроль',
        revision: 1,
        type: 'smb',
        remote_path: '/team',
        usages: { reports: [], incomplete: true },
        actions: { view: true, use: false, edit: true, manage: false },
      };
      const api = '**/api/v1/recipients';
      await page.route(api + '?*', (r) => r.fulfill({ json: { items: [record], total: 1 } }));
      const writes: string[] = [];
      await page.route(api + '/' + id, (r) => {
        if (r.request().method() !== 'GET') writes.push(r.request().method());
        return r.fulfill({ headers: { ETag: '"1"' }, json: record });
      });
      await page.goto('/recipients');
      await expect(page.getByText('Всего: 1')).toBeVisible();
      await expect(page.getByRole('link', { name: 'Создать получателя' })).toHaveCount(
        allowed ? 1 : 0,
      );
      await page.getByRole('link', { name: record.name, exact: true }).click();
      const field = page.getByLabel('Путь SMB');
      await expect(field).toHaveValue('/team');
      await expect(field).toHaveJSProperty('readOnly', !allowed);
      await expect(page.getByText('Часть связей недоступна для просмотра.')).toBeVisible();
      await expect(page.getByRole('button', { name: /^Доступ$|Удалить получателя/ })).toHaveCount(
        0,
      );
      record.actions.edit = false;
      await page.reload();
      await expect(field).toHaveJSProperty('readOnly', true);
      record.actions.view = false;
      await page.route(api + '/' + id, (r) =>
        r.fulfill({ status: 404, json: { error: 'not_found' } }),
      );
      await page.goto('/recipients/' + id);
      await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toBeVisible();
      await expect(field).toHaveCount(0);
      expect(writes).toEqual([]);
    },
  );
}

test('@G12 редактор выбирает доступный охват и не видит скрытого адресата', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, permissions: ['manage_delivery'] } }),
  );
  await page.route('**/api/v1/recipients?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({
      json: { items: [{ ...readerRights, id, name: 'Заявки', active: true }], total: 1 },
    }),
  );
  await page.route('**/api/v1/groups?purpose=alert', (r) =>
    r.fulfill({ json: { items: [{ id, name: 'Поддержка' }], total: 1 } }),
  );
  await page.goto('/alert-rules/new');
  const scope = page.getByLabel(/^Охват/);
  await expect(scope).toHaveValue('reports');
  await expect(scope.locator('option[value=all]')).toHaveCount(0);
  await page.getByLabel('Заявки').check();
  await scope.selectOption('groups');
  await page.getByLabel('Поддержка').check();
  await page.route('**/api/v1/alert-rules/' + id, (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        ...readerRights,
        id,
        revision: 1,
        owner_missing: true,
        name: 'Контроль',
        enabled: true,
        scope: { kind: 'groups', ids: [id] },
        events: ['failed'],
      },
    }),
  );
  await page.goto('/alert-rules/' + id);
  await expect(page.getByLabel(/^Получатель/).locator('option:checked')).toHaveText(
    'Недоступный получатель',
  );
  await expect(page.getByText(/нужно назначить владельца/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Открыть получателя' })).toHaveCount(0);
});

for (const [role, path] of [
  ['viewer', '/users'],
  ['editor', '/groups'],
] as const) {
  test('@UX03.03 закрытый раздел ' + path, async ({ page }) => {
    await session(page, role);
    const requests: string[] = [];
    await page.route('**/api/v1' + path + '**', (route) => {
      requests.push(route.request().url());
      return route.fulfill({ json: {} });
    });
    await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    await page.goto(path);
    await expect(page).toHaveURL('/reports');
    await expect(page.getByText('Этот раздел недоступен в текущей учётной записи.')).toBeVisible();
    await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
    expect(requests).toEqual([]);
  });
}

test('@UX03.03 из редактора в разрешённый просмотр, затем закрытый отчёт и чужой запуск', async ({
  page,
}) => {
  await session(page, 'viewer');
  const path = '/reports/' + id;
  const report = {
    id,
    revision: 1,
    ...readerRights,
    name: 'sla',
    title: 'Контроль',
    active: true,
    uses_period: false,
    outputs: [{ node_id: 'out', title: 'Итоги', formats: ['csv'] }],
  };
  const hidden = (r: Route) =>
    r.fulfill({
      status: 404,
      json: { error: 'not_found', message: report.title, request_id: 'hidden-code' },
    });
  await page.route('**/api/v1' + path, (r) => r.fulfill({ json: report }));
  await page.goto(path + '/edit');
  await expect(page).toHaveURL(path);
  const notice = page.getByText('Открыли в режиме просмотра. Редактирование недоступно.');
  await expect(notice).toBeVisible();
  await expect(page.getByRole('heading', { name: report.title })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Редактировать' })).toHaveCount(0);
  await session(page, 'editor');
  await page.goto(path + '/edit');
  await expect(page).toHaveURL(path);
  await expect(notice).toBeVisible();
  await page.route('**/api/v1' + path, hidden);
  await page.reload();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(notice).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'К каталогу' })).toHaveAttribute('href', '/reports');
  await expect(page.getByRole('button', { name: /Повторить|Обновить отчёт/ })).toHaveCount(0);
  await page.route('**/api/v1/runs/' + id, hidden);
  await page.goto('/runs/' + id);
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'К журналу' })).toHaveAttribute('href', '/runs');
  await expect(page.getByRole('button', { name: /Повторить/ })).toHaveCount(0);
  await page.goBack();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.locator('body')).not.toContainText(/Контроль|hidden-code/);
});
