import { ownerRights } from './report-rights';
import { expect, test, type Page, type Route } from '@playwright/test';
import { button } from './graph-fixture';
import { contracts } from './contracts';

const link = (page: Page, name: string) => page.getByRole('link', { name, exact: true });
const history = '/reports/42/versions';
const path = '**/api/v1/reports/42';
const me = {
  id: 'editor',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'editor',
  source: 'local',
  permissions: [],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};
const nodes = [
  { id: 'source', component: 'src.http' },
  {
    id: 'src_postgres',
    component: 'src.postgres',
    connection: 'db',
    properties: { query: 'select 1' },
  },
];
function dsl(version: number) {
  return {
    schema_version: 2,
    name: 'Sales',
    title: 'Продажи ' + version,
    active: version === 1,
    nodes,
  };
}
function metadata(version: number) {
  return {
    version,
    author: { id: '17', login: 'irina' },
    comment: 'Снимок ' + version,
    created_at: '2026-12-19T13:15:00Z',
  };
}

async function setup(page: Page, archived = false, id = '42') {
  const path = '**/api/v1/reports/' + id;
  const current = {
    version: 3,
    revision: 7,
    updated_at: '2026-12-19T13:15:00Z',
    archived,
    ...ownerRights,
    dsl: dsl(3),
    id,
    access: { all: false, groups: [] },
  };
  const reply = (route: Route) =>
    route.fulfill({
      headers: { ETag: `"report:${id}:${current.revision}"` },
      json: { ...current, active: current.dsl.active },
    });
  await contracts(page);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route(path, reply);
  await page.route(path + '/versions?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    const offset = Number(params.get('offset'));
    const limit = Number(params.get('limit'));
    const items = Array.from({ length: current.version }, (_, i) => metadata(current.version - i));
    return r.fulfill({ json: { total: items.length, items: items.slice(offset, offset + limit) } });
  });
  await page.route(path + '/versions/*', (r) => {
    const version = Number(new URL(r.request().url()).pathname.split('/').at(-1));
    return r.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({
        ...metadata(version),
        dsl: { ...dsl(version), 'x-ui': { n: 'exact' } },
      }).replace('"exact"', '9007199254740993'),
    });
  });
  const comparisons: string[] = [];
  await page.route(path + '/diff?*', (r) => {
    const q = new URL(r.request().url()).searchParams;
    comparisons.push(q.get('from') + '→' + q.get('to'));
    return r.fulfill({ json: { changes: [] } });
  });
  const matches: string[] = [];
  await page.route(path + '/rollback', (r) => {
    const request = r.request();
    expect(request.method()).toBe('POST');
    expect(request.postDataJSON()).toEqual({ version: 1 });
    expect(request.headers()['x-csrf-token']).toBe('csrf');
    matches.push(request.headers()['if-match']!);
    current.revision++;
    current.version++;
    current.dsl = dsl(1);
    return reply(r);
  });
  return { current, matches, comparisons };
}

test('@F28 историческая схема сохраняет черновик', async ({ page }) => {
  await setup(page);
  await page.goto('/reports/42/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Несохранённый заголовок');
  await expect(link(page, 'Версии описания')).toBeVisible();
  await link(page, 'Версии описания').click();
  await link(page, 'Версия 1').click();
  await expect(page).toHaveURL(new RegExp(history + '/1$'));
  await button(page, 'JSON').click();
  await expect(page.getByText(/9007199254740993/).first()).toBeVisible();
  await button(page, 'Схема').click();
  await expect(button(page, 'Узел source, src.http')).toBeVisible();
  await expect(page.locator('.react-flow__attribution')).toHaveCount(0);
  await button(page, 'Увеличить').click();
  await button(page, 'Вписать граф').click();
  await button(page, 'Редактировать').click();
  await page.getByRole('menuitem', { name: 'Редактор' }).click();
  await expect(title).toHaveValue('Несохранённый заголовок');
  await button(page, 'Отменить').click();
  await expect(title).toHaveValue('Продажи 3');
});

test('@F28 прямая ссылка выделяет исторический узел, архив доступен только для чтения', async ({
  page,
}) => {
  const { matches } = await setup(page, true);
  await page.goto(history + '/1?node_id=src_postgres');
  await expect(button(page, 'Узел src_postgres, src.postgres')).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(page.locator('.react-flow__node.draggable')).toHaveCount(0);
  await expect(button(page, 'Откатить к версии 1')).toHaveCount(0);
  expect(matches).toEqual([]);
});

test('@F28 отсутствующий узел и недоступный снимок не заменяются текущими', async ({ page }) => {
  await setup(page);
  await page.goto(history + '/1?node_id=lost');
  await expect(page.getByRole('alert')).toContainText(/lost/);
  await page.route(path + '/versions/2', (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await link(page, 'Версия 2').click();
  await expect(page.getByRole('alert')).toContainText(/недоступен/);
  await expect(page.locator('pre')).toHaveCount(0);
  await expect(button(page, 'Откатить к версии 2')).toHaveCount(0);
});

test('@F28 зритель не получает снимок по прямой ссылке', async ({ page }) => {
  let reads = 0;
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'viewer' } }));
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(path + '**', (r) => {
    reads++;
    return r.abort();
  });
  await page.goto(history + '/1');
  await expect(page).toHaveURL(/\/reports$/);
  expect(reads).toBe(0);
});

test('@C01 № 026, 070 @F28 страницы истории и направленное сравнение без потери точности', async ({
  page,
}) => {
  const { current } = await setup(page);
  current.version = current.revision = 21;
  await page.route(path + '/diff?*', (r) => {
    const q = new URL(r.request().url()).searchParams;
    if (q.get('from') !== '21' || q.get('to') !== '1') return r.fallback();
    const changes = [
      {
        path: '/x-ui/new',
        old_present: false,
        new_present: true,
        old_value: null,
        new_value: null,
      },
      {
        path: '/x-ui/order',
        old_present: true,
        new_present: true,
        old_value: [3, 2],
        new_value: [1, 'exact'],
      },
    ];
    return r.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ changes }).replace('"exact"', '9007199254740993'),
    });
  });
  await page.goto(history);
  await expect(link(page, 'Версия 21')).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'Снимок 21' })).toContainText(/irina.*2026/);
  await expect(page.getByText('Снимок 21', { exact: true })).toBeVisible();
  await expect(link(page, 'Версия 1')).toHaveCount(0);
  const from = page.getByLabel('От версии', { exact: true });
  const to = page.getByLabel('До версии', { exact: true });
  const compare = button(page, 'Сравнить');
  await expect(from).toBeHidden();
  await compare.press('Enter');
  await expect(from).toBeFocused();
  await from.fill('21');
  await expect(button(page, 'Показать различия')).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(compare).toBeFocused();
  await button(page, 'Далее').click();
  await expect(link(page, 'Версия 1')).toBeVisible();
  await compare.click();
  await expect(from).toHaveValue('21');
  await to.fill('1');
  await button(page, 'Показать различия').click();
  await expect(page.getByRole('row').filter({ hasText: '/x-ui/new' })).toContainText(
    /Отсутствует\s*null/,
  );
  await expect(page.getByRole('row').filter({ hasText: '/x-ui/order' })).toContainText(
    /\[\s*3,\s*2\s*\]\s*\[\s*1,\s*9007199254740993\s*\]/,
  );
  await compare.click();
  await from.fill('2');
  await button(page, 'Показать различия').click();
  await expect(page.getByText('Различий нет.')).toBeVisible();
});

async function rollback(page: Page) {
  await button(page, 'Откатить к версии 1').click();
  await button(page, 'Создать версию').click();
}

test('@F28 отмена и откат с версии 3 на 1 создаёт версию 4', async ({ page }) => {
  const { matches } = await setup(page);
  await page.goto('/reports/42/edit');
  await page.getByLabel('Заголовок', { exact: true }).fill('Локальные правки');
  await link(page, 'Версии описания').click();
  await link(page, 'Версия 1').click();
  await button(page, 'Откатить к версии 1').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(/3.*1/);
  await expect(dialog).toContainText(/выключена.*включена/);
  await expect(dialog).toContainText(/прав|доступ/i);
  await expect(dialog).toContainText(/секрет/i);
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Отмена').click();
  expect(matches).toEqual([]);
  await rollback(page);
  await expect(page.getByText(/Создана версия 4/)).toBeVisible();
  await expect(link(page, 'Версия 4')).toBeVisible();
  await button(page, 'Редактировать').click();
  await page.getByRole('menuitem', { name: 'Редактор' }).click();
  await button(page, 'Перенести правки').click();
  await expect(page.getByRole('dialog')).toContainText('Локальные правки');
  await expect(page.getByRole('dialog')).toContainText('Продажи 1');
  expect(matches).toEqual(['"report:42:7"']);
});

for (const version of [3, 4]) {
  test('@F28 конфликт ревизии, актуальная версия ' + version + ', затем 422', async ({ page }) => {
    const { comparisons, current } = await setup(page);
    const matches: string[] = [];
    await page.route(path + '/rollback', (r) => {
      matches.push(r.request().headers()['if-match']!);
      if (matches.length === 1) {
        current.revision++;
        current.version = version;
        current.dsl = dsl(version);
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      }
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [
            { path: '/nodes/1/connection', code: 'not_found', message: 'Подключение удалено' },
          ],
        },
      });
    });
    await page.goto(history + '/1');
    await rollback(page);
    await expect.poll(() => comparisons.at(-1)).toBe(version + '→1');
    await expect(page.getByText('Различий нет.')).toBeVisible();
    expect(matches).toEqual(['"report:42:7"']);
    await rollback(page);
    await expect(page.getByText(/Узел № 2 · Подключение/)).toBeVisible();
    await expect(page.getByText(/\/nodes\/1\/connection/)).toHaveCount(0);
    expect(matches).toEqual(['"report:42:7"', '"report:42:8"']);
    expect(current.version).toBe(version);
  });
}

test('@F28 после отказа в чтении снимка повтор выполняется вручную', async ({ page }) => {
  await setup(page);
  let reads = 0;
  await page.route(path + '/versions/1', (route) => {
    if (++reads === 1) return route.fulfill({ status: 403, json: { error: 'forbidden' } });
    return route.fallback();
  });
  await page.goto(history + '/1');
  await expect(page.getByText('Недостаточно прав для этого действия.').first()).toBeVisible();
  expect(reads).toBe(1);
  await button(page, 'Повторить').click();
  await button(page, 'JSON').click();
  await expect(page.locator('pre')).toContainText('Продажи 1');
  expect(reads).toBe(2);
});

test('@F28 возврат из снимка к исходному HTML-результату', async ({ page }) => {
  await setup(page);
  const source = '/reports/42/dashboards/source/versions/15';
  await page.goto(source);
  await button(page, 'Редактировать').click();
  await page.getByRole('menuitem', { name: 'Версии описания' }).click();
  await link(page, 'Версия 1').click();
  await link(page, 'Отчёт').click();
  await expect(page).toHaveURL(new RegExp(source + '$'));
});

for (const archived of [false, true]) {
  test(
    '@C07 № 022, 023 управление в просмотре · ' + (archived ? 'архив' : 'вне архива'),
    async ({ page }) => {
      const { current } = await setup(page, archived);
      Object.assign(current, { group_names: ['Продажи'], groups_partial: true });
      await page.goto('/reports/42');
      const edit = button(page, 'Редактировать');
      await edit.press('Enter');
      await expect(page.getByRole('menuitem')).toHaveText([
        'Полная информация',
        archived ? 'Открыть JSON' : 'Редактор',
        'Версии описания',
        ...(archived ? [] : ['Доступ']),
        'Публичные ссылки',
      ]);
      await page.keyboard.press('Escape');
      await expect(edit).toBeFocused();
      await expect(page.locator('main').getByRole('link', { name: 'Запуски' })).toHaveCount(0);
      await edit.click();
      await page.getByRole('menuitem', { name: 'Полная информация' }).click();
      const info = page.getByRole('dialog', { name: 'Полная информация' });
      await expect(info.locator('time')).toHaveAttribute('datetime', current.updated_at);
      await expect(info).toContainText('Группы — Продажи');
      await expect(info).toContainText('Часть групп скрыта');
      await page.keyboard.press('Escape');
      await expect(info).toBeHidden();
      await expect(edit).toBeFocused();
    },
  );
}

test('@G05 № 024, 025 команды отчёта и истории не сдвигают длинное название на телефоне', async ({
  page,
}) => {
  const { current } = await setup(page);
  current.dsl.title = 'Длинное название отчёта о продажах '.repeat(4);
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto('/reports/42');
  const edit = button(page, 'Редактировать');
  const back = link(page, 'К каталогу');
  let actionTop: number | undefined;
  for (const name of ['Версии описания', 'Редактор']) {
    await expect(edit).toBeVisible();
    await expect(page.getByRole('heading', { name: /Длинное название/ })).toBeVisible();
    const [left, right] = await page
      .getByRole('navigation', { name: 'Действия отчёта' })
      .evaluate((bar) => {
        const bounds = (selector: string) => {
          const { x, y, width, height } = bar.querySelector(selector)!.getBoundingClientRect();
          return { x, y: y + window.scrollY, width, height };
        };
        return [bounds('a'), bounds('button')] as const;
      });
    actionTop ??= left.y;
    expect(left.y).toBe(actionTop);
    expect(left.y).toBe(right.y);
    expect(left.x + left.width).toBeLessThan(right.x);
    expect(Math.min(left.height, right.height)).toBeGreaterThanOrEqual(44);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
    await back.focus();
    await page.keyboard.press('Tab');
    await expect(edit).toBeFocused();
    await edit.press('Enter');
    await page.getByRole('menuitem', { name, exact: true }).click();
    if (name === 'Версии описания') {
      await link(page, 'Версия 1').click();
      await expect(page).toHaveURL(history + '/1');
    }
  }
  await expect(page).toHaveURL('/reports/42/edit');
  await back.click();
  await expect(page).toHaveURL('/reports');
});

test('@G05 № 009 из снимка к исходной строке каталога, из создания к кнопке', async ({ page }) => {
  await setup(page);
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          {
            id: '42',
            name: 'Sales',
            title: 'Продажи',
            active: true,
            archived: false,
            all: true,
            groups: [],
            ...ownerRights,
            updated_at: '2026-12-01T10:00:00Z',
          },
        ],
      },
    }),
  );
  await page.goto('/reports');
  const search = page.getByRole('searchbox').first();
  await search.fill('Sales');
  const row = page.getByRole('link', { name: /Продажи Sales/ });
  await row.click();
  await button(page, 'Редактировать').click();
  await page.getByRole('menuitem', { name: 'Версии описания' }).click();
  await link(page, 'Версия 2').click();
  await link(page, 'К каталогу').click();
  await expect(row).toBeFocused();
  await expect(search).toHaveValue('Sales');
  const create = link(page, 'Создать отчёт');
  await create.click();
  await link(page, 'К каталогу').click();
  await expect(create).toBeFocused();
  await expect(search).toHaveValue('Sales');
});

test('@G10 отказ сравнения скрывает историю и запоздалый снимок', async ({ page }) => {
  await setup(page);
  let release!: () => void;
  const paused = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(path + '/versions/1', async (route) => {
    await paused;
    await route.fallback();
  });
  await page.route(path + '/diff?*', (route) =>
    route.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  const pending = page.waitForRequest('**/api/v1/reports/42/versions/1');
  await page.goto(history + '/1');
  await pending;
  await expect(link(page, 'Версия 1')).toBeVisible();
  await button(page, 'Сравнить').click();
  await button(page, 'Показать различия').click();
  await expect(page.getByRole('alert')).toContainText('недоступен');
  release();
  await expect(button(page, 'Редактировать')).toHaveCount(0);
  await expect(link(page, 'Версия 1')).toHaveCount(0);
  await expect(page.locator('pre')).toHaveCount(0);
  await page.route(path, (route) => route.fulfill({ status: 404, json: { error: 'not_found' } }));
  await button(page, 'Повторить').click();
  await expect(page.getByRole('alert')).toContainText('недоступен');
  await expect(button(page, 'Сравнить')).toHaveCount(0);
});

test('@C01 № 027, 075 из JSON к выбранному узлу только в открытой версии', async ({ page }) => {
  await setup(page);
  await page.route(path + '/versions/*', (r) => {
    const version = Number(r.request().url().split('/').pop());
    const nodes = [
      { id: 'data', component: 'src.http' },
      { id: 'output', component: 'snk.report', inputs: ['data'] },
    ];
    return r.fulfill({ json: { ...metadata(version), dsl: { ...dsl(version), nodes } } });
  });
  const data = button(page, 'Узел data, src.http');
  const output = button(page, 'Узел output, snk.report');
  await page.goto(history);
  await expect(data).toBeVisible();
  await page.goto(history + '/1?node_id=output');
  await expect(output).toHaveAttribute('aria-pressed', 'true');
  await data.click();
  await button(page, 'JSON').click();
  const checked = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(page.locator('pre')).toContainText('Продажи 1');
  await button(page, 'Схема').click();
  await expect(data).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'JSON').click();
  await link(page, 'Версия 2').click();
  await expect(data).toHaveAttribute('aria-pressed', 'false');
  await expect(output).toHaveAttribute('aria-pressed', 'false');
  await data.click();
  await setup(page, false, '43');
  await page.goto('/reports/43/versions/2');
  await expect(button(page, 'Узел source, src.http')).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('@C01 № 027 старую схему можно прочитать в JSON', async ({ page }) => {
  await setup(page);
  await page.route(path + '/versions/1', (r) =>
    r.fulfill({ json: { ...metadata(1), dsl: { ...dsl(1), schema_version: 1 } } }),
  );
  await page.goto(history + '/1');
  await expect(page.getByRole('alert')).toContainText('Схема поддерживает только DSL версии 2');
  await button(page, 'JSON').click();
  await expect(page.locator('pre')).toContainText('Продажи 1');
});

test('@C01 № 070 сравнение только разных версий по прямому адресу', async ({ page }) => {
  const { current, comparisons } = await setup(page);
  current.version = 1;
  await page.goto(history + '/1?from=1&to=1');
  await expect(link(page, 'Версия 1')).toBeVisible();
  const compare = button(page, 'Сравнить');
  await expect(compare).toHaveCount(0);
  current.version = 2;
  await page.goto(history + '/2?from=2&to=2');
  await compare.click();
  const show = button(page, 'Показать различия');
  await show.click();
  await expect(compare).toBeFocused();
  await expect(page.getByText('Различий нет.')).toBeVisible();
  await compare.click();
  await page.getByLabel('До версии').fill('1');
  await expect(show).toBeDisabled();
  await page.getByLabel('От версии').fill('2');
  await show.click();
  await expect.poll(() => comparisons).toEqual(['1→2', '2→1']);
});
