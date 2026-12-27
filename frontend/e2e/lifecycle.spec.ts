import { contracts } from './contracts';
import { ownerRights, readerRights } from './report-rights';
import { expect, test, type Page } from '@playwright/test';

const row = {
  id: '42',
  name: 'Sales',
  title: 'Продажи',
  active: false,
  all: false,
  groups: [],
  ...ownerRights,
  updated_at: '2026-12-01T10:00:00Z',
  last_run_status: null,
};

async function catalog(page: Page, role: string, archived = true, nodes: unknown[] = []) {
  let visible = true;
  let revision = 2;
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: 'user',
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
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({
      json: {
        items: visible
          ? [
              {
                ...row,
                ...(role === 'viewer' ? readerRights : ownerRights),
                archived,
                uses_period: role === 'viewer' ? true : undefined,
              },
            ]
          : [],
        total: Number(visible),
      },
    }),
  );
  await page.route('**/api/v1/reports/42', (r) => {
    if (r.request().method() !== 'GET') return r.fallback();
    return r.fulfill({
      headers: { ETag: '"rev-' + revision + '"' },
      json: {
        id: row.id,
        version: 1,
        revision,
        active: row.active,
        archived,
        ...ownerRights,
        dsl: { name: row.name, title: row.title, schema_version: 2, nodes },
      },
    });
  });
  await page.goto(archived ? '/reports?archived=true' : '/reports');
  await expect(page.getByRole('link', { name: /Продажи Sales/ })).toBeVisible();
  return {
    remove: () => {
      visible = false;
    },
    change: () => {
      revision++;
    },
  };
}

async function action(page: Page, label: string) {
  await page.getByRole('button', { name: 'Действия' }).click();
  await page.getByRole('menuitem', { name: label, exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  return dialog.getByRole('button', { name: label, exact: true });
}

test('@F27 @R04 редактор копирует архив с ревизией оригинала, занятое имя сохраняется в форме', async ({
  page,
}) => {
  await catalog(page, 'editor');
  let copies = 0;
  await page.route('**/reports/42/copy', (r) => {
    const req = r.request();
    expect(req.headers()['if-match']).toBe('"rev-2"');
    expect(req.headers()['x-csrf-token']).toBe('csrf');
    expect(req.postDataJSON()).toEqual({
      name: copies ? 'Other' : 'Deleted',
      comment: 'Новая группа',
    });
    return copies++
      ? r.fulfill({ status: 201, json: { id: '43' } })
      : r.fulfill({ status: 409, json: { error: 'report_name_conflict' } });
  });
  await page.getByRole('button', { name: 'Действия' }).click();
  await expect(page.getByRole('menuitem')).toHaveText(['Копировать']);
  await page.keyboard.press('Escape');
  const submit = await action(page, 'Копировать');
  const name = page.getByLabel('Имя копии');
  await name.fill('Deleted');
  await page.getByLabel('Комментарий').fill('Новая группа');
  await submit.click();
  await expect(page.getByRole('dialog')).toContainText(/после удаления/);
  await expect(name).toHaveValue('Deleted');
  await name.fill('Other');
  await submit.click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(copies).toBe(2);
});

test('@F27 @R04 восстановление показывает недостающие зависимости, после исправления обновляет архив', async ({
  page,
}) => {
  const data = await catalog(page, 'admin');
  let missing = true;
  await page.route('**/reports/42/restore', (r) => {
    expect(r.request().postDataJSON()).toEqual({});
    if (missing) {
      missing = false;
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: '/nodes/0', code: 'not_found', message: 'Нет подключения orders' }],
          request_id: 'req-1',
        },
      });
    }
    data.remove();
    return r.fulfill({ json: { id: '42' } });
  });
  const button = await action(page, 'Восстановить');
  await button.click();
  await expect(page.getByRole('dialog')).toContainText('Узел № 1 · Объект не найден');
  await expect(page.getByRole('dialog')).not.toContainText('req-1');
  await button.click();
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
});

test('@F27 @R04 удаление требует подтверждения и завершения запуска', async ({ page }) => {
  const data = await catalog(page, 'admin');
  let count = 0;
  await page.route('**/reports/42', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    expect(r.request().method()).toBe('DELETE');
    expect(r.request().postDataJSON()).toEqual({ confirm: true });
    if (!count++) return r.fulfill({ status: 409, json: { error: 'run_in_progress' } });
    data.remove();
    return r.fulfill({ status: 204 });
  });
  const button = await action(page, 'Удалить навсегда');
  await expect(page.getByRole('dialog')).toContainText(/журнал/i);
  await expect(page.getByRole('dialog')).toContainText(/навсегда/);
  expect(count).toBe(0);
  await button.click();
  await expect(page.getByRole('dialog')).toContainText(/завершения запуска/);
  await button.click();
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
});

test('@F27 @R04 редактор подтверждает архив повторно при смене ревизии', async ({ page }) => {
  const data = await catalog(page, 'editor', false);
  let count = 0;
  await page.route('**/reports/42/archive', (r) => {
    expect(r.request().postDataJSON()).toEqual({});
    expect(r.request().headers()['if-match']).toBe(count ? '"rev-3"' : '"rev-2"');
    if (!count++) {
      data.change();
      return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }
    data.remove();
    return r.fulfill({ json: { id: '42' } });
  });
  const button = await action(page, 'Архивировать');
  await expect(page.getByRole('dialog')).toContainText(/ссылки/);
  await button.click();
  await expect(page.getByRole('dialog')).toContainText('Ревизия 3');
  expect(count).toBe(1);
  await button.click();
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
});

test('@F27 @R04 зрителю недоступны действия редактора', async ({ page }) => {
  await catalog(page, 'viewer', false);
  await expect(page.getByRole('button', { name: 'Действия' })).toHaveCount(0);
});

test('@F27 @R04 неизвестный результат копирования проверяется по имени без повтора', async ({
  page,
}) => {
  await catalog(page, 'editor');
  let attempts = 0;
  await page.route('**/reports/42/copy', (r) =>
    ++attempts === 1
      ? r.fulfill({ status: 500, json: { error: 'internal_error' } })
      : r.fulfill({
          status: 429,
          headers: { 'Retry-After': '12' },
          json: { error: 'rate_limited' },
        }),
  );
  await page.route('**/reports?*', (r) => {
    expect(new URL(r.request().url()).searchParams.get('q')).toBe('Copy');
    return r.fulfill({ json: { total: 1, items: [{ ...row, name: 'Copy', archived: false }] } });
  });
  const submit = await action(page, 'Копировать');
  await page.getByLabel('Имя копии').fill('Copy');
  await submit.click();
  await expect(page.getByRole('dialog')).toContainText('уже есть отчёт');
  expect(attempts).toBe(1);
  await submit.click();
  await expect(page.getByRole('dialog')).toContainText('через 12 с.');
});

test('@F27 @R04 при повторном открытии после CSRF не теряются поля копии', async ({ page }) => {
  await catalog(page, 'editor');
  await page.route('**/reports/42/copy', (r) =>
    r.fulfill({ status: 403, json: { error: 'csrf_failed' } }),
  );
  const submit = await action(page, 'Копировать');
  await page.getByLabel('Имя копии').fill('KeepCopy');
  await page.getByLabel('Комментарий').fill('Для группы');
  await submit.click();
  await expect(page.getByText(/повторите действие вручную/).first()).toBeVisible();
  await action(page, 'Копировать');
  await expect(page.getByLabel('Имя копии')).toHaveValue('KeepCopy');
  await expect(page.getByLabel('Комментарий')).toHaveValue('Для группы');
});

for (const width of [1280, 360]) {
  test('@R04 меню крайних строк без сдвига соседей · ' + width, async ({ page }) => {
    await page.setViewportSize({ width, height: 640 });
    await catalog(page, 'editor', false);
    const items = ['First', 'Middle', row.name].map((name, i) => ({
      ...row,
      name,
      id: String(40 + i),
      archived: false,
      active: i !== 2,
    }));
    await page.route('**/api/v1/reports?*', (r) =>
      r.fulfill({ json: { items, total: items.length } }),
    );
    await page.getByRole('button', { name: 'Обновить список' }).click();
    const rows = page.getByLabel('Список отчётов').locator('tbody tr, li');
    await expect(rows).toHaveCount(3);
    const geometry = () =>
      rows.evaluateAll((list) =>
        list.map((r) => {
          const { top, height } = r.getBoundingClientRect();
          return [top + scrollY, height];
        }),
      );
    const before = await geometry();
    const actions = page.getByRole('button', { name: 'Действия' });
    if (width === 360) {
      await expect(actions.first()).toHaveCSS('min-width', '44px');
      await expect(actions.first()).toHaveCSS('min-height', '44px');
    }
    await actions.first().click();
    const menu = page.getByRole('menu');
    await expect(menu).toBeInViewport({ ratio: 1 });
    await expect(menu.getByRole('menuitem')).toHaveText([
      'Запустить с рассылкой',
      'Копировать',
      'Архивировать',
    ]);
    expect(await geometry()).toEqual(before);
    await page.getByRole('heading', { name: 'Отчёты', exact: true }).click();
    await expect(menu).toBeHidden();
    await actions.last().press('Enter');
    await expect(menu).toBeInViewport({ ratio: 1 });
    await expect(menu.getByRole('menuitem')).toHaveText(['Копировать', 'Архивировать']);
    expect(await geometry()).toEqual(before);
    await page.keyboard.press('Escape');
    await expect(actions.last()).toBeFocused();
    await actions.last().press('Enter');
    await expect(menu.getByRole('menuitem').first()).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(menu.getByRole('menuitem', { name: 'Архивировать' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('dialog')).toContainText(row.name);
    await page.getByRole('button', { name: 'Отмена' }).click();
    await expect(actions.last()).toBeFocused();
  });
}

test('@G10 при потере прав на копирование каталог обновляется целиком', async ({ page }) => {
  const { remove } = await catalog(page, 'editor', false);
  remove();
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({ json: { id: '42', ...readerRights } }),
  );
  await page.getByRole('button', { name: 'Действия' }).click();
  await page.getByRole('menuitem', { name: 'Копировать' }).click();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByText('Sales')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Действия' })).toHaveCount(0);
});

test('@B04 копия требует совместимую замену для каждого локального подключения', async ({
  page,
}) => {
  const key = '@report:11111111-1111-4111-8111-111111111111';
  await catalog(
    page,
    'editor',
    true,
    ['a', 'b'].map((id) => ({ id, component: 'src.postgres', connection: key })),
  );
  await page.route('**/api/v1/components', (r) =>
    r.fulfill({ json: [{ name: 'src.postgres', connection: { kinds: ['postgres'] } }] }),
  );
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: [
          { name: key, kind: 'postgres', scope: 'report', display_name: 'db' },
          { name: 'other', kind: 'http', scope: 'personal' },
          { name: 'db', kind: 'postgres', scope: 'personal' },
        ],
      },
    }),
  );
  await page.route('**/api/v1/reports/42/copy', (r) =>
    r.fulfill({ status: 201, json: { id: '43' } }),
  );
  const submit = await action(page, 'Копировать');
  await page.getByLabel('Имя копии').fill('copy');
  const field = page.getByLabel('Замена для db · a, b');
  await expect(field.locator('option')).toHaveCount(2);
  await expect(submit).toBeDisabled();
  await field.selectOption('db');
  const request = page.waitForRequest('**/api/v1/reports/42/copy');
  await submit.click();
  expect((await request).postDataJSON()).toEqual({
    name: 'copy',
    connection_replacements: { [key]: 'db' },
  });
});

test('@C01 № 154 архив открывает JSON из строки и карточки', async ({ page }) => {
  await contracts(page);
  await catalog(page, 'editor');
  const json = page.getByLabel('JSON отчёта');
  await page.getByRole('link', { name: 'Открыть JSON' }).click();
  await expect(json).toHaveJSProperty('readOnly', true);
  await page.getByText('Свойства', { exact: true }).click();
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await expect(page.getByRole('link', { name: 'Открыть JSON' })).toBeVisible();
  await page.getByRole('link', { name: 'Открыть JSON' }).click();
  await expect(json).toHaveJSProperty('readOnly', true);
  await page.getByText('Свойства', { exact: true }).click();
  await page.goBack();
  await expect(page.getByRole('link', { name: 'Открыть JSON' })).toBeVisible();
  await page.goBack();
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveJSProperty('readOnly', true);
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await page.getByRole('link', { name: /Продажи Sales/ }).click();
  await page.getByRole('button', { name: 'Редактировать' }).click();
  await page.getByRole('menuitem', { name: 'Открыть JSON' }).click();
  await expect(json).toHaveJSProperty('readOnly', true);
});
