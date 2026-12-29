import { expect, test } from '@playwright/test';
import { session, id } from './lua-fixture';
import { contracts } from './contracts';
import { button } from './graph-fixture';
import type { DatasetDraft } from '../src/shared/api';
const api = '**/api/v1/datasets';
const path = '/datasets/' + id;
const item = { id, name: 'Заказы', level: 'manage', description: '', published: false };

test('Создание, два выхода, параметры и публикация сохранённой ревизии', async ({ page }) => {
  await session(page);
  await contracts(page);
  let draft: DatasetDraft;
  let revision = 1;
  const etag = () => '"dataset:' + id + ':' + revision + '"';
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(api, (r) => {
    draft = r.request().postDataJSON();
    expect(draft.definition.nodes[1]?.inputs).toEqual(['src_postgres']);
    expect(draft.definition.outputs).toEqual(
      ['src_postgres', 'xf_sql'].map((node) => ({
        node,
        table: node,
        columns: [{ name: 'id', type: 'integer' }],
      })),
    );
    expect(draft.definition.parameters).toMatchObject([
      { name: 'region', type: 'string', required: true, default: 'Север' },
    ]);
    return r.fulfill({ status: 201, json: { id }, headers: { ETag: etag() } });
  });
  await page.route(api + '/' + id, (r) => r.fulfill({ json: item }));
  await page.route(api + '/' + id + '/draft', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ headers: { ETag: etag() }, json: draft });
    expect(r.request().headers()['if-match']).toBe(etag());
    if (revision > 1) return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    const next = r.request().postDataJSON();
    expect(next).toEqual({ ...draft, description: 'Сводка' });
    draft = next;
    revision++;
    return r.fulfill({ status: 204, headers: { ETag: etag() } });
  });
  await page.route(api + '/' + id + '/publish', (r) => {
    expect(r.request().headers()['if-match']).toBe(etag());
    revision++;
    return r.fulfill({ json: { version: 3 }, headers: { ETag: etag() } });
  });
  await page.goto('/datasets');
  await page.getByText('Создать набор').click();
  await page.getByLabel('Название набора').fill(item.name);
  await button(page, 'Выбрать компонент').click();
  await expect(button(page, 'Добавить snk.report')).toHaveCount(0);
  await button(page, 'Добавить db · postgres · Личное').click();
  await page.getByLabel('SQL', { exact: true }).fill('select 1 as id');
  await button(page, 'Добавить').click();
  await page.getByLabel('Найти узел или компонент').fill('xf.sql');
  await button(page, 'Добавить xf.sql').click();
  await page.getByLabel('Добавить вход', { exact: true }).selectOption('src_postgres');
  await page.getByLabel('SQL', { exact: true }).fill('select id from src_postgres');
  for (let i = 0; i < 2; i++) {
    await button(page, 'Добавить выход').click();
    await button(page, 'Добавить колонку').nth(i).click();
    await page.getByLabel('Имя колонки').nth(i).fill('id');
    await page.getByLabel('Тип колонки').nth(i).selectOption('integer');
  }
  await button(page, 'Параметры').click();
  await button(page, 'Добавить параметр').click();
  await page.getByLabel('Имя параметра').fill('region');
  await page.getByLabel('Обязательный').check();
  await page.getByLabel('Задать умолчание').check();
  await page.locator('[name="/parameters/0/default"]').fill('Север');
  await button(page, 'Редактор').click();
  await expect(page.getByLabel('Имя колонки')).toHaveCount(2);
  const save = button(page, 'Сохранить черновик');
  const publish = button(page, 'Опубликовать');
  await save.click();
  await expect(page).toHaveURL(path + '/edit');
  await page.reload();
  await page.getByLabel('Описание', { exact: true }).fill('Сводка');
  await page.getByRole('link', { name: 'Параметры' }).click();
  await expect(page.getByLabel('Имя параметра')).toHaveValue('region');
  await page.goBack();
  await expect(page).toHaveURL(path + '/edit');
  await expect(page.getByLabel('Описание', { exact: true })).toHaveValue('Сводка');
  await expect(publish).toBeDisabled();
  await save.click();
  await expect(save).toBeDisabled();
  await page.route(
    api + '/' + id + '/publish',
    (r) => r.fulfill({ status: 422, json: { error: 'validation_failed' } }),
    { times: 1 },
  );
  await publish.click();
  await expect(page.getByRole('alert')).toContainText('Проверьте');
  await publish.click();
  await expect(page.getByText('Опубликована версия 3.')).toBeVisible();
  await page.getByLabel('Название набора').fill('Изменения');
  await save.click();
  await expect(page.getByRole('alert')).toContainText('Сравните изменения');
  await expect(page.getByLabel('Название набора')).toHaveValue('Изменения');
  await expect(publish).toBeDisabled();
});

test('Отзыв права редактирования закрывает черновик при перепроверке', async ({ page }) => {
  await session(page);
  await contracts(page);
  let level = 'edit';
  let reads = 0;
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      json: {
        ...item,
        level,
        graph: {
          schema_version: 2,
          nodes: [{ id: 'a', component: 'src.postgres' }],
          outputs: [{ node: 'a', table: 'orders' }],
        },
      },
    }),
  );
  await page.route(api + '/' + id + '/draft', (r) => {
    reads++;
    return r.fulfill({
      headers: { ETag: '"1"' },
      json: { name: item.name, definition: { schema_version: 2, nodes: [], outputs: [] } },
    });
  });
  await page.goto(path + '/edit');
  await page.getByLabel('Название набора').fill('Локальные правки');
  for (const access of ['edit', 'view', 'use']) {
    level = access;
    const read = page.waitForResponse(api + '/' + id);
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await read;
    if (access === 'edit')
      await expect(page.getByLabel('Название набора')).toHaveValue('Локальные правки');
    if (access === 'view') await expect(page.getByText(/→ orders/)).toBeVisible();
    if (access !== 'edit') await expect(page.getByLabel('Название набора')).toHaveCount(0);
  }
  await expect(page).toHaveURL(path);
  await expect(page.getByText('Редактор')).toHaveCount(0);
  expect(reads).toBe(2);
});

test('Доступ к текущему черновику проверяется отдельно от предупреждения публикации', async ({
  page,
}) => {
  await session(page);
  await contracts(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ json: { ...item, connection_warning: true } }),
  );
  await page.route(api + '/' + id + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { name: item.name, definition: { schema_version: 2, nodes: [], outputs: [] } },
    }),
  );
  await page.route(
    api + '/' + id + '/draft',
    (r) => r.fulfill({ status: 422, json: { error: 'validation_failed' } }),
    { times: 1 },
  );
  await page.goto(path + '/edit');
  await expect(page.getByRole('alert')).toContainText('Проверьте');
  await expect(page.getByLabel('Название набора')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'К наборам данных' })).toBeVisible();
  await button(page, 'Повторить загрузку').click();
  await expect(page.getByLabel('Название набора')).toHaveValue(item.name);
  await expect(page.getByText(/Нет доступа к подключению/)).toBeVisible();
});

test('Перепроверка сессии во время создания не теряет ответ и не дублирует POST', async ({
  page,
}) => {
  await session(page);
  await contracts(page);
  await page.route(api + '/' + id, (r) => r.fulfill({ json: item }));
  await page.route(api + '/' + id + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { name: item.name, definition: { schema_version: 2, nodes: [], outputs: [] } },
    }),
  );
  const pending = new Promise<import('@playwright/test').Route>((resolve) => {
    void page.route(api, (r) => resolve(r));
  });
  await page.goto('/datasets/new');
  await page.getByLabel('Название набора').fill(item.name);
  const save = button(page, 'Сохранить черновик');
  await save.click();
  const request = await pending;
  const checked = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(page.getByLabel('Название набора')).toHaveValue(item.name);
  await expect(save).toBeDisabled();
  await request.fulfill({ status: 201, json: { id } });
  await expect(page).toHaveURL(path + '/edit');
});
