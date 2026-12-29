import { expect, test } from '@playwright/test';
import type { DashboardDraft } from '../src/shared/api';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const dashboard = '**/api/v1' + path;
const library = '**/api/v1/library-panels';
const panelURL = library + '/' + id;

test('Библиотека отделяет копию и локальный макет от связанных данных', async ({ page }) => {
  await session(page);
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections: [{ id, name: 'warehouse', kind: 'postgres' }] } }),
  );
  await page.route('**/api/v1/components', (r) => r.fulfill({ json: { items: [] } }));
  const name = 'Просроченные заявки';
  const panel = {
    title: 'По отделам',
    nodes: [
      {
        id: 'orders',
        component: 'src.postgres',
        connection: 'warehouse',
        properties: { number: 123456 },
      },
    ],
    source: { scope: 'local' as const, node: 'orders', table: 'orders' },
  };
  const json = (data: unknown) => JSON.stringify(data).replaceAll('123456', '9007199254740993');
  const layout = { x: 0, y: 0, w: 4, h: 3 };
  let draft: DashboardDraft = {
    name,
    definition: {
      schema_version: 2,
      items: [{ panel: 'orders' }],
      panels: [{ id: 'orders', layout, ...panel }],
    },
  };
  let rev = 1;
  let version = 1;
  const summary = () => ({ id, name, version, revision: version, level: 'manage' });
  await page.route(dashboard, (r) =>
    r.fulfill({ json: { id, name, description: '', level: 'edit' } }),
  );
  await page.route(dashboard + '/draft', (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe('"' + rev + '"');
      draft = JSON.parse(r.request().postData()!.replaceAll('9007199254740993', '123456'));
      expect(
        r
          .request()
          .postData()!
          .match(/9007199254740993/g),
      ).toHaveLength(draft.definition.panels.length);
      return r.fulfill({ status: 204, headers: { ETag: '"' + ++rev + '"' } });
    }
    return r.fulfill({
      body: json(draft),
      contentType: 'application/json',
      headers: { ETag: '"' + rev + '"' },
    });
  });
  await page.route(library, (r) => {
    expect(r.request().postData()).toBe(json({ name, panel }));
    return r.fulfill({ status: 201, json: { id } });
  });
  await page.route(library + '?*', (r) => r.fulfill({ json: { items: [summary()], total: 1 } }));
  await page.route(panelURL, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe('"panel1"');
      expect(r.request().postData()).toContain('9007199254740993');
      panel.title = r.request().postDataJSON().panel.title;
      version++;
      rev++;
      for (const item of draft.definition.panels)
        if (item.library) {
          item.library.version = version;
          item.title = panel.title;
        }
      return r.fulfill({ status: 204 });
    }
    return r.fulfill({
      body: json({ ...summary(), panel }),
      contentType: 'application/json',
      headers: { ETag: '"panel' + version + '"' },
    });
  });
  await page.route(panelURL + '/versions?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [{ name, panel, version, created_at: '2026-12-29T10:00:00Z', created_by: id }],
      },
    }),
  );
  await page.route(panelURL + '/access', (r) =>
    r.fulfill({
      headers: { ETag: '"panel1"' },
      json: { owner_id: id, users: [], groups: [], everyone: null },
    }),
  );
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click();
  const saved = () => expect(page.getByText('Черновик сохранён')).toBeVisible();
  await page.goto(path + '?edit=1');
  await click('Сохранить в библиотеку');
  await page.getByLabel('Название в библиотеке').fill(name);
  const draftRead = page.waitForResponse(dashboard + '/draft');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await draftRead;
  await expect(page.getByLabel('Название в библиотеке')).toHaveValue(name);
  await click('Создать в библиотеке');
  await click('История версий');
  await expect(page.getByText('Автор — ' + id, { exact: false })).toBeVisible();
  await click('Права');
  await expect(page.getByLabel(/UUID владельца/)).toHaveValue(id);
  await click('Закрыть');
  for (const action of ['Добавить копию', 'Добавить связанную панель']) {
    await click('Из библиотеки');
    await page.getByLabel('Панель из библиотеки').selectOption(id);
    await click(action);
    await saved();
  }
  expect(draft.definition.panels[0]?.layout).toEqual(layout);
  expect(draft.definition.panels[1]).not.toHaveProperty('library');
  expect(draft.definition.panels[2]?.library).toEqual({ id, version });
  await expect(page.getByLabel('Заголовок панели')).toHaveCount(0);
  await click('Данные');
  await page.getByLabel('Граф данных').selectOption('panel_2');
  await expect(page.getByLabel('Источник панели')).toBeDisabled();
  await expect(page.getByText('Открыть JSON')).toHaveCount(0);
  await expect(page.getByText('Разрешить доступ дашборду')).toBeVisible();
  await click('Макет');
  await click('Переместить panel_2');
  await click('Связанная панель · версия 1');
  await click('Редактировать для всех');
  await page.getByLabel('Заголовок в библиотеке').fill('Новый заголовок');
  await page.getByLabel('Название в библиотеке').fill('Новая версия');
  await click('Открыть JSON');
  await page
    .getByLabel('JSON графа')
    .fill(
      '[{"id":"orders","component":"src.postgres","connection":"warehouse","properties":{"a":9007199254740993}}]',
    );
  const reopened = page.waitForResponse(panelURL);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await reopened;
  await expect(page.getByLabel('Заголовок в библиотеке')).toHaveValue('Новый заголовок');
  await expect(page.getByLabel('Название в библиотеке')).toHaveValue('Новая версия');
  await click('Открыть JSON');
  await expect(page.getByLabel('JSON графа')).toHaveValue(/"a":9007199254740993/);
  await click('Обновить для всех');
  await click('Обновить панели');
  await expect(page.getByText('Новый заголовок', { exact: true })).toBeVisible();
  await click('Переместить panel_2');
  await click('Отвязать панель');
  await saved();
  expect(draft.definition.panels[1]?.title).toBe('По отделам');
  expect(draft.definition.panels[2]).not.toHaveProperty('library');
  await expect(page.getByLabel('Заголовок панели')).toHaveValue('Новый заголовок');
});

test('Библиотека при загрузке, ошибке, пустом списке и праве просмотра', async ({ page }) => {
  await session(page);
  const name = 'Продажи';
  await page.route(dashboard, (r) => r.fulfill({ json: { id, name, level: 'edit' } }));
  await page.route(dashboard + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { name, definition: { schema_version: 2, panels: [], nodes: [{ id: 'orders' }] } },
    }),
  );
  const card = { id, name, level: 'edit', version: 1, revision: 1 };
  await page.route(panelURL, (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { ...card, panel: { visualization: { kind: 'table' } } },
    }),
  );
  let count = 0;
  await page.route(library + '?*', async (r) => {
    if (++count === 1) {
      await expect(page.getByText('Загружаем библиотеку…')).toBeVisible();
      return r.fulfill({ status: 503, json: { error: 'unavailable' } });
    }
    const items = count === 2 ? [] : [card];
    return r.fulfill({ json: { items, total: items.length } });
  });
  await page.goto(path + '?edit=1');
  const open = page.getByRole('button', { name: 'Из библиотеки' });
  await open.press('Enter');
  const dialog = page.getByRole('dialog');
  await dialog.getByText('Повторить', { exact: true }).click();
  await expect(dialog.getByText(/Нет доступных панелей/)).toBeVisible();
  await page.keyboard.press('Escape');
  await open.press('Enter');
  await dialog.getByLabel('Панель из библиотеки').selectOption(id);
  await dialog.getByText('Редактировать для всех').click();
  await dialog.getByLabel('Заголовок в библиотеке').fill('Личные изменения');
  await dialog.getByLabel('Содержимое панели').selectOption('divider');
  await expect(dialog.getByLabel('Визуализация')).toHaveCount(0);
  await dialog.getByLabel('Содержимое панели').selectOption('');
  await expect(dialog.getByLabel('Визуализация')).toBeVisible();
  card.level = 'view';
  const restored = page.waitForResponse(panelURL);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await restored;
  await expect(dialog.getByLabel('Заголовок в библиотеке')).toHaveCount(0);
  const add = dialog.getByText('Добавить связанную панель');
  await expect(add).toBeDisabled();
  await expect(dialog.getByText('Редактировать для всех')).toHaveCount(0);
  await expect(dialog.getByText('Права')).toHaveCount(0);
  await dialog.getByLabel('Общая таблица').selectOption('0');
  await expect(add).toBeEnabled();
});
