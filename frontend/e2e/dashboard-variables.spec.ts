import { accountAction } from './account-menu';
import { expect, test } from '@playwright/test';
import type { DashboardDraft } from '../src/shared/api';
import { id, session } from './lua-fixture';

test('каскад вариантов, исключения и исправление цикла в черновике', async ({ page }) => {
  await session(page);
  const path = '/dashboards/' + id;
  const api = '**/api/v1' + path;
  let rev = 1;
  let draft: DashboardDraft = {
    name: 'Продажи',
    definition: {
      schema_version: 2,
      panels: [{ id: 'sales' }, { id: 'average' }, { id: 'outside' }],
      items: [{ panel: 'outside' }],
      tabs: [
        {
          id: 'regions',
          items: [{ panel: 'sales' }, { group: { id: 'summary', panels: ['average'] } }],
        },
      ],
      nodes: [
        {
          id: 'cities',
          component: 'src.postgres',
          connection: 'geo',
          properties: { query: 'select city, country from cities' },
        },
      ],
      variables: [
        { id: 'country', type: 'single', column: 'country', scope: 'dashboard', options: ['РФ'] },
      ],
    },
  };
  await page.route(api, (r) => r.fulfill({ json: { id, name: draft.name, level: 'edit' } }));
  await page.route(api + '/draft', (r) => {
    const headers = () => ({ ETag: '"' + rev + '"' });
    if (r.request().method() === 'GET') return r.fulfill({ headers: headers(), json: draft });
    expect(r.request().headers()['if-match']).toBe(headers().ETag);
    const next: DashboardDraft = r.request().postDataJSON();
    if (next.definition.variables?.[0]?.depends_on?.city)
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: '/variables/0/depends_on/city', code: 'cycle' }],
        },
      });
    draft = next;
    rev++;
    return r.fulfill({ status: 204, headers: headers() });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const saved = page.getByText('Черновик сохранён');
  await page.goto(path + '?edit=1');
  await button('Переменные').click();
  await expect(button('Переменные')).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('textbox', { name: 'По одному значению в строке' }).fill('РФ\nКазахстан');
  await button('Добавить переменную').click();
  await field('ID переменной').fill('city');
  await field('Колонка фильтра').fill('city');
  await field('Тип').selectOption('multi');
  await field('Область действия').selectOption('tab');
  await field('Вкладка').selectOption('regions');
  await expect(field('Исключить outside')).toHaveCount(0);
  await field('Исключить average').check();
  await field('Варианты').selectOption({ label: 'cities · cities' });
  await field('Колонка вариантов').fill('city');
  await field('Колонка для country').fill('country');
  await expect(saved).toBeVisible();
  expect(draft.definition.variables).toEqual([
    {
      id: 'country',
      type: 'single',
      column: 'country',
      scope: 'dashboard',
      options: ['РФ', 'Казахстан'],
    },
    {
      id: 'city',
      type: 'multi',
      column: 'city',
      scope: 'tab',
      target: 'regions',
      exclude: ['average'],
      source: { scope: 'shared', node: 'cities', table: 'cities' },
      option_column: 'city',
      depends_on: { country: 'country' },
    },
  ]);
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 800 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      );
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({ path: '/tmp/vars412' + theme + width + '.png', fullPage: true });
    }
  }
  await page.reload();
  await button('Переменные').click();
  await expect(button('Переменные')).toHaveAttribute('aria-pressed', 'true');
  await expect(field('ID переменной')).not.toBeEditable();
  await expect(page.getByRole('textbox', { name: 'По одному значению в строке' })).toHaveValue(
    'РФ\nКазахстан',
  );
  await field('Варианты').selectOption({ label: 'cities · cities' });
  await field('Колонка вариантов').fill('country');
  await expect(saved).toBeVisible();
  await field('Колонка для city').fill('city');
  await expect(page.getByRole('alert')).toContainText('Проверьте введённые данные');
  await expect(field('Колонка для city')).toHaveValue('city');
  expect(draft.definition.variables?.[0]?.depends_on).toBeUndefined();
  await field('Колонка для city').clear();
  await expect(saved).toBeVisible();
  expect(draft.definition.variables?.[0]?.depends_on).toBeUndefined();
  await button('city').click();
  await expect(field('Исключить average')).toBeChecked();
  await expect(field('Колонка для country')).toHaveValue('country');
  await field('Тип').selectOption('period');
  await field('Область действия').selectOption('group');
  await expect(field('Исключить average')).not.toBeChecked();
  await expect(field('Исключить sales')).toHaveCount(0);
  await expect(saved).toBeVisible();
  expect(draft.definition.variables?.[1]).toEqual({
    id: 'city',
    type: 'period',
    column: 'city',
    scope: 'group',
    target: 'summary',
  });
  await button('Удалить переменную').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Удалить переменную' }).click();
  await expect(saved).toBeVisible();
  expect(draft.definition.variables).toHaveLength(1);
});

test('@UX01.08 охват и исключения сохраняются по переменной, области и цели', async ({ page }) => {
  await session(page);
  const path = '/dashboards/' + id;
  const api = '**/api/v1' + path;
  const city = { id: 'city', type: 'text', column: 'city', scope: 'dashboard' } as const;
  const year = { ...city, id: 'year', column: 'year' };
  let draft: DashboardDraft = {
    name: 'Продажи',
    definition: {
      schema_version: 2,
      panels: [
        { id: 'sales', title: 'Выручка' },
        { id: 'details', title: 'Заказы по городам' },
      ],
      tabs: [
        { id: 'main', items: [{ panel: 'sales' }] },
        { id: 'orders', items: [{ group: { id: 'summary', panels: ['details'] } }] },
      ],
      variables: [city, year],
    },
  };
  let rev = 1;
  await page.route(api, (r) => r.fulfill({ json: { id, name: draft.name, level: 'edit' } }));
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ headers: { ETag: '"' + rev + '"' }, json: draft });
    expect(r.request().headers()['if-match']).toBe('"' + rev + '"');
    draft = r.request().postDataJSON();
    rev++;
    return r.fulfill({ status: 204, headers: { ETag: '"' + rev + '"' } });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const scope = field('Область действия');
  const details = field('Исключить Заказы по городам');
  await page.goto(path + '?edit=1');
  await button('Переменные').click();
  await details.check();
  await expect(page.getByText('В области фильтра · Выручка', { exact: true })).toBeVisible();
  expect(rev).toBe(1);
  await scope.selectOption('tab');
  await field('Вкладка').selectOption('orders');
  await expect(details).not.toBeChecked();
  await details.check();
  await field('Вкладка').selectOption('main');
  await field('Вкладка').selectOption('orders');
  await expect(details).toBeChecked();
  await scope.selectOption('group');
  await expect(details).not.toBeChecked();
  await scope.selectOption('panel');
  await field('Панель').selectOption('details');
  await button('year').click();
  await scope.selectOption('tab');
  await field('Вкладка').selectOption('orders');
  await expect(details).not.toBeChecked();
  await scope.selectOption('dashboard');
  await button('city').click();
  await scope.selectOption('tab');
  await expect(field('Вкладка')).toHaveValue('orders');
  await expect(details).toBeChecked();
  await scope.selectOption('dashboard');
  await expect(details).toBeChecked();
  await expect(page.getByText('Черновик сохранён')).toBeVisible();
  expect(draft.definition.variables).toEqual([{ ...city, exclude: ['details'] }, year]);
  await page.reload();
  await button('Переменные').click();
  await expect(field('Исключить Заказы по городам')).toBeChecked();
});
